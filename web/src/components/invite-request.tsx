import { useState, type FormEvent } from 'react';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { apiFetch } from '@/lib/api';

// Ask for an invite (CF-B38, docs/specs/invite-requests.md). Shown on the
// Create an account tab, under the invite field, only while invite_required
// is true; the caller decides that.
//
// The server answers 202 for every well-formed address, so the confirmation
// says the same thing whatever the address, and nothing is remembered on the
// device: the form's state lives only in this component.
//
// The words are the same in the iPhone app (CF-B38b). Change both together.
function messageFor(status: number): string {
  if (status === 400) return 'Enter a valid email address.';
  if (status === 429) return 'Too many tries. Please wait a minute and try again.';
  return 'Something went wrong. Please try again.';
}

export function InviteRequest({ startOpen = false }: { startOpen?: boolean } = {}) {
  const [open, setOpen] = useState(startOpen);
  const [email, setEmail] = useState('');
  const [busy, setBusy] = useState(false);
  const [done, setDone] = useState(false);
  const [err, setErr] = useState('');

  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setErr('');
    try {
      const r = await apiFetch(
        '/api/invite-requests',
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ email: email.trim() }),
        },
        { publicEndpoint: true },
      );
      if (r.status !== 202) {
        setErr(messageFor(r.status));
        return;
      }
      setDone(true);
    } catch {
      setErr(messageFor(0));
    } finally {
      setBusy(false);
    }
  }

  if (done) {
    return (
      <div role="status" className="space-y-1 rounded-md border p-3 text-sm">
        <p className="font-semibold">Request received</p>
        <p className="text-muted-foreground">
          We let people in a few at a time and read every request ourselves, so it can take a few
          days. If there&rsquo;s room, we&rsquo;ll email you an invite code. Already have an
          account? Use Sign in; you don&rsquo;t need a code.
        </p>
      </div>
    );
  }

  if (!open) {
    return (
      <button
        type="button"
        onClick={() => setOpen(true)}
        className="self-start text-sm text-primary hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
      >
        No code? Ask for an invite
      </button>
    );
  }

  return (
    <form onSubmit={submit} className="w-full space-y-2">
      <Label htmlFor="invite-request-email">Email</Label>
      <Input
        id="invite-request-email"
        type="email"
        autoComplete="email"
        value={email}
        onChange={(e) => setEmail(e.target.value)}
        placeholder="you@example.com"
        required
      />
      <p className="text-xs text-muted-foreground">
        We&rsquo;ll use your address only to answer this request.
      </p>
      {err && <p className="text-sm text-destructive">{err}</p>}
      <Button type="submit" variant="outline" className="w-full" disabled={busy || !email.trim()}>
        {busy ? 'Sending…' : 'Ask for an invite'}
      </Button>
    </form>
  );
}
