import { useEffect, useRef, useState, type ReactNode } from 'react';
import { Button } from '@/components/ui/button';
import { mutatingFetch, NETWORK_ERROR_MESSAGE, statusMessage } from '@/lib/api';
import { useAuth } from '@/lib/auth';
import { needsAlertChannel } from '@/lib/types';

// Asked after an alert is turned on when there is nowhere to send it (CF-B42).
// "Email me" is the only thing here that opts anyone in, and "Not now" leaves
// the alert on: the shows still reach the feed.
export function AlertPrompt({
  name,
  addAddress,
  takeFocus = false,
  onDone,
}: {
  name: string;
  // Finishes "There's no email address on your account." with the way to add
  // one from where the prompt is.
  addAddress: ReactNode;
  // For a prompt that replaces what held focus. It goes to the question, not
  // a button, so a repeated Enter cannot opt anyone in.
  takeFocus?: boolean;
  onDone: () => void;
}) {
  const { auth, setMe } = useAuth();
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState('');
  const [noAddress, setNoAddress] = useState(false);
  const question = useRef<HTMLParagraphElement>(null);

  useEffect(() => {
    if (takeFocus) question.current?.focus();
  }, [takeFocus]);

  if (auth.kind !== 'signed_in' || !needsAlertChannel(auth.me)) return null;
  const me = auth.me;

  async function emailMe() {
    setBusy(true);
    setErr('');
    setNoAddress(false);
    try {
      const r = await mutatingFetch('/api/me/email-prefs', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ instant_notify_opt_in: true }),
      });
      // 409 is email_required, the only conflict this endpoint answers.
      if (r.status === 409) {
        setNoAddress(true);
        return;
      }
      if (!r.ok) {
        setErr(statusMessage(r.status, { 400: "That setting didn't save. Reload and try again." }));
        return;
      }
      setMe({ ...me, instant_notify_opt_in: true });
      onDone();
    } catch {
      setErr(NETWORK_ERROR_MESSAGE);
    } finally {
      setBusy(false);
    }
  }

  return (
    <div role="status" className="flex flex-col gap-3 rounded-md border border-border p-4 text-sm">
      <p ref={question} tabIndex={-1} className="break-words font-medium">
        Alerts are on for {name}. How should we tell you?
      </p>
      <p className="text-muted-foreground">Push notifications are available in the iPhone app.</p>
      {noAddress && !me.email && <p>There's no email address on your account. {addAddress}</p>}
      {err && <p className="text-destructive">{err}</p>}
      <div className="flex flex-wrap gap-2">
        <Button size="sm" onClick={emailMe} disabled={busy}>
          {busy ? 'Saving…' : 'Email me'}
        </Button>
        <Button size="sm" variant="ghost" onClick={onDone} disabled={busy}>
          Not now
        </Button>
      </div>
    </div>
  );
}
