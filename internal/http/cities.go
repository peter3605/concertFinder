package http

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/peterho/concertfinder/internal/auth"
	"github.com/peterho/concertfinder/internal/concerts"
	"github.com/peterho/concertfinder/internal/db"
	"github.com/peterho/concertfinder/internal/geocoding"
	"github.com/peterho/concertfinder/internal/jobs"
)

// maxCityLabel is the longest label a client may send or a geocoder name is
// kept at.
const maxCityLabel = 60

// citiesAvailable is the one rule for who may keep extra cities
// (docs/decisions/0003-extra-cities-without-spotify.md).
func citiesAvailable(u db.User) bool { return u.CitiesAvailable() }

// CitiesHandler serves /me/cities (CF-B47a, docs/specs/cities.md).
type CitiesHandler struct {
	Pool     *pgxpool.Pool
	Geocoder *geocoding.Client
}

// cityDTO is one extra city. Additive-only from here on (CFI-3).
type cityDTO struct {
	ID          string  `json:"id"`
	Label       string  `json:"label"`
	Latitude    float64 `json:"latitude"`
	Longitude   float64 `json:"longitude"`
	RadiusMiles int     `json:"radius_miles"`
}

type citiesResponse struct {
	Available bool      `json:"available"`
	Max       int       `json:"max"`
	Cities    []cityDTO `json:"cities"`
}

func toCityDTO(c db.UserCity) cityDTO {
	return cityDTO{ID: c.ID.String(), Label: c.Label, Latitude: c.Latitude, Longitude: c.Longitude, RadiusMiles: c.RadiusMiles}
}

func (h *CitiesHandler) user(w http.ResponseWriter, r *http.Request) (db.User, bool) {
	w.Header().Set("Cache-Control", "no-store")
	u, ok := auth.FullUserFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return db.User{}, false
	}
	return u, true
}

// List lists the cities even when they are not available, so a client can show
// and delete what an account already holds.
func (h *CitiesHandler) List(w http.ResponseWriter, r *http.Request) {
	u, ok := h.user(w, r)
	if !ok {
		return
	}
	cs, err := db.ListUserCities(r.Context(), h.Pool, u.ID)
	if err != nil {
		slog.Error("cities: list failed", "err", err, "user", u.ID)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	out := citiesResponse{Available: citiesAvailable(u), Max: db.MaxExtraCities, Cities: make([]cityDTO, 0, len(cs))}
	for _, c := range cs {
		out.Cities = append(out.Cities, toCityDTO(c))
	}
	writeJSON(w, out)
}

type postCityRequest struct {
	Query       string   `json:"query,omitempty"`
	Latitude    *float64 `json:"latitude,omitempty"`
	Longitude   *float64 `json:"longitude,omitempty"`
	RadiusMiles int      `json:"radius_miles"`
	Label       string   `json:"label,omitempty"`
}

// Post adds a city. Validation, geocoding, rounding and the visit cap are
// PUT /location's, because a city is scanned like any location: the same
// five-minute job, so the same defence against an account walking coordinates.
func (h *CitiesHandler) Post(w http.ResponseWriter, r *http.Request) {
	u, ok := h.user(w, r)
	if !ok {
		return
	}
	if !citiesAvailable(u) {
		writeJSONStatus(w, http.StatusForbidden, map[string]string{"error": "cities_not_available"})
		return
	}
	var req postCityRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBody)).Decode(&req); err != nil {
		http.Error(w, "invalid body: "+err.Error(), http.StatusBadRequest)
		return
	}
	if req.RadiusMiles < 1 || req.RadiusMiles > 500 {
		http.Error(w, "radius_miles must be 1..500", http.StatusBadRequest)
		return
	}
	label := strings.TrimSpace(req.Label)
	if utf8.RuneCountInString(label) > maxCityLabel {
		http.Error(w, "label must be at most 60 characters", http.StatusBadRequest)
		return
	}
	// A NUL passes every other check and then fails the INSERT as a 500.
	if strings.ContainsFunc(label, unicode.IsControl) {
		http.Error(w, "label must not contain control characters", http.StatusBadRequest)
		return
	}
	if req.Latitude != nil && req.Longitude != nil {
		if !validCoords(*req.Latitude, *req.Longitude) {
			http.Error(w, "latitude must be -90..90 and longitude -180..180", http.StatusBadRequest)
			return
		}
	} else if req.Query == "" {
		http.Error(w, "supply query OR (latitude, longitude)", http.StatusBadRequest)
		return
	}
	// Full: refused before the geocoder and the visit are spent. AddUserCity
	// checks again under its lock, which is what two racing adds meet.
	if existing, err := db.ListUserCities(r.Context(), h.Pool, u.ID); err != nil {
		slog.Error("cities: count failed", "err", err, "user", u.ID)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	} else if len(existing) >= db.MaxExtraCities {
		writeJSONStatus(w, http.StatusConflict, map[string]string{"error": "too_many_cities"})
		return
	}

	var lat, lng float64
	if req.Latitude != nil && req.Longitude != nil {
		lat, lng = *req.Latitude, *req.Longitude
	} else {
		res, err := h.Geocoder.Search(r.Context(), req.Query)
		if err != nil {
			if errors.Is(err, geocoding.ErrNotFound) {
				http.Error(w, "no match for that location", http.StatusNotFound)
				return
			}
			slog.Error("geocode failed", "err", err)
			http.Error(w, "geocode failed", http.StatusBadGateway)
			return
		}
		lat, lng = res.Latitude, res.Longitude
		if !validCoords(lat, lng) {
			slog.Warn("geocode returned an out-of-range point", "lat", lat, "lng", lng)
			http.Error(w, "no usable match for that location", http.StatusNotFound)
			return
		}
		// The geocoder's name wins over a typed label, as the spec says; it is
		// cut to the label's limit so a long Nominatim name stays bounded.
		name := strings.TrimSpace(res.DisplayName)
		if strings.ContainsFunc(name, unicode.IsControl) {
			// The geocoder's name is third-party text: refuse it rather than
			// store a byte the database rejects.
			slog.Warn("geocode returned a name with control characters")
			http.Error(w, "geocode failed", http.StatusBadGateway)
			return
		}
		label = truncateRunes(name, maxCityLabel)
	}
	lat, lng = roundCoord(lat), roundCoord(lng)
	if label == "" {
		label = fmt.Sprintf("%.2f, %.2f", lat, lng)
	}

	locKey := jobs.LocationKey(concerts.Location{Latitude: lat, Longitude: lng, RadiusMiles: req.RadiusMiles})
	c, err := db.AddUserCity(r.Context(), h.Pool, db.UserCity{
		UserID: u.ID, Latitude: lat, Longitude: lng, RadiusMiles: req.RadiusMiles, Label: label,
	}, locKey, maxDailyLocations)
	if err != nil {
		if errors.Is(err, db.ErrLocationCap) {
			w.Header().Set("Retry-After", strconv.Itoa(secondsUntilNextUTCDay(time.Now())))
			http.Error(w,
				"too many different locations today; returning to a location you already used today is always allowed",
				http.StatusTooManyRequests)
			return
		}
		if errors.Is(err, db.ErrTooManyCities) {
			writeJSONStatus(w, http.StatusConflict, map[string]string{"error": "too_many_cities"})
			return
		}
		slog.Error("cities: add failed", "err", err, "user", u.ID)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	writeJSONStatus(w, http.StatusCreated, toCityDTO(c))
}

// Delete removes a city and its snapshot. Another user's id, or one that does
// not exist, is the same 404.
func (h *CitiesHandler) Delete(w http.ResponseWriter, r *http.Request) {
	u, ok := h.user(w, r)
	if !ok {
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	found, err := db.DeleteUserCity(r.Context(), h.Pool, u.ID, id, func(c db.UserCity) string {
		return jobs.LocationKey(jobs.CityLocation(c))
	})
	if err != nil {
		slog.Error("cities: delete failed", "err", err, "user", u.ID)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if !found {
		http.NotFound(w, r)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func truncateRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}
