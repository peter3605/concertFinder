package http

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
)

// The App Store ID is spelled in three places that nothing relates at compile
// time: the Safari banner tag, the site's link and the iOS project. A
// mismatch sends visitors to someone else's listing with no error anywhere.
func appStoreIDs(t *testing.T, index, link, project string) (string, string, string) {
	t.Helper()
	find := func(s, pattern string) string {
		m := regexp.MustCompile(pattern).FindStringSubmatch(s)
		if m == nil {
			return ""
		}
		return m[1]
	}
	return find(index, `name="apple-itunes-app"\s+content="app-id=(\d+)"`),
		find(link, `APP_STORE_APP_ID\s*=\s*'(\d+)'`),
		find(project, `CF_APP_STORE_APP_ID:\s*"(\d+)"`)
}

func readRepoFile(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile("../../" + rel)
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	return string(b)
}

// appStoreIDProblem is the whole check, apart from the files it is given, so
// the test below can watch it refuse bad input.
func appStoreIDProblem(t *testing.T, index, link, project string) string {
	t.Helper()
	a, b, c := appStoreIDs(t, index, link, project)
	if a == "" || b == "" || c == "" {
		return fmt.Sprintf("an App Store ID is missing: index.html=%q app-store.ts=%q project.yml=%q", a, b, c)
	}
	if a != b || b != c {
		return fmt.Sprintf("App Store IDs differ: index.html=%q app-store.ts=%q project.yml=%q", a, b, c)
	}
	return ""
}

func TestAppStoreIDsAgree(t *testing.T) {
	if p := appStoreIDProblem(t,
		readRepoFile(t, "web/index.html"),
		readRepoFile(t, "web/src/lib/app-store.ts"),
		readRepoFile(t, "ios/project.yml")); p != "" {
		t.Fatal(p)
	}
}

// The real files, each with its ID removed and then changed: the check must
// refuse all six, or a drift in one of them would pass.
func TestAppStoreIDCheckRefusesEachRealFileWhenBroken(t *testing.T) {
	names := []string{"web/index.html", "web/src/lib/app-store.ts", "ios/project.yml"}
	id, _, _ := appStoreIDs(t, readRepoFile(t, names[0]), "", "")
	if id == "" {
		t.Fatal("no App Store ID in web/index.html")
	}
	for i, name := range names {
		for what, repl := range map[string]string{"missing": "", "different": "1" + id} {
			files := make([]string, len(names))
			for j, n := range names {
				files[j] = readRepoFile(t, n)
			}
			files[i] = strings.ReplaceAll(files[i], id, repl)
			if appStoreIDProblem(t, files[0], files[1], files[2]) == "" {
				t.Errorf("%s with its ID %s was accepted", name, what)
			}
		}
	}
}

func TestAppStoreIDCheckFailsOnMissingOrDifferent(t *testing.T) {
	idx := `<meta name="apple-itunes-app" content="app-id=111" />`
	lnk := `export const APP_STORE_APP_ID = '111';`
	prj := `CF_APP_STORE_APP_ID: "111"`
	if a, b, c := appStoreIDs(t, idx, lnk, prj); a != "111" || b != "111" || c != "111" {
		t.Fatalf("well-formed input not read: %q %q %q", a, b, c)
	}
	if a, _, _ := appStoreIDs(t, "", lnk, prj); a != "" {
		t.Fatalf("missing tag read as %q", a)
	}
	if _, b, _ := appStoreIDs(t, idx, "", prj); b != "" {
		t.Fatalf("missing constant read as %q", b)
	}
	if _, _, c := appStoreIDs(t, idx, lnk, ""); c != "" {
		t.Fatalf("missing setting read as %q", c)
	}
	if _, b, _ := appStoreIDs(t, idx, `export const APP_STORE_APP_ID = '222';`, prj); b == "111" {
		t.Fatal("different constant read as the same")
	}
}

func TestSiteMetadataDoesNotMentionSpotify(t *testing.T) {
	index := readRepoFile(t, "web/index.html")
	// og:image:alt describes the picture, which is out of scope here.
	var lines []string
	for _, l := range strings.Split(index, "\n") {
		if !strings.Contains(l, "og:image:alt") {
			lines = append(lines, l)
		}
	}
	for name, text := range map[string]string{
		"web/index.html":              strings.Join(lines, "\n"),
		"web/public/site.webmanifest": readRepoFile(t, "web/public/site.webmanifest"),
	} {
		low := strings.ToLower(text)
		for _, word := range []string{"spotify", "listening", "listen to"} {
			if strings.Contains(low, word) {
				t.Errorf("%s mentions %q", name, word)
			}
		}
	}
}
