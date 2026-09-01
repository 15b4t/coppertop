import { useState } from "react";
import { confirmPasswordReset, requestPasswordReset } from "../api";
import { Button } from "../kit";

export interface PasswordResetFormProps {
  onSwitchToLogin: () => void;
}

/**
 * Two steps: request a reset (always "succeeds" from the UI's point of
 * view -- internal/auth.RequestPasswordReset deliberately returns the same
 * result whether or not the email exists, to avoid account enumeration),
 * then confirm with a token.
 *
 * There is no real email transport in this environment
 * (internal/mail.DevSender, docs/plan/phase_02.md's accepted dev-stub): it
 * only logs the reset link to the BACKEND server's own stdout and keeps an
 * in-memory record with no HTTP endpoint exposing it. So, honestly, the
 * only way to get the token in this dev environment is to look at the
 * backend process's log output (a line starting `[dev-mail]`) and copy the
 * `token=` value out of the URL it logged -- there is no page this UI can
 * show that "receives" the email. The token field below is a real,
 * functional input wired to POST /api/auth/password-reset/confirm; it just
 * has no autofill source in dev.
 */
export function PasswordResetForm({ onSwitchToLogin }: PasswordResetFormProps) {
  const [step, setStep] = useState<"request" | "confirm" | "done">("request");
  const [email, setEmail] = useState("");
  const [token, setToken] = useState("");
  const [newPassword, setNewPassword] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);

  const handleRequest = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    setSubmitting(true);
    try {
      await requestPasswordReset(email);
      setStep("confirm");
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setSubmitting(false);
    }
  };

  const handleConfirm = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    setSubmitting(true);
    try {
      await confirmPasswordReset(token.trim(), newPassword);
      setStep("done");
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setSubmitting(false);
    }
  };

  if (step === "done") {
    return (
      <div className="flex w-80 flex-col gap-3">
        <h1 className="font-heading text-lg font-semibold text-app-text">Password reset</h1>
        <p className="text-sm text-app-dim">Your password has been updated. You can log in with it now.</p>
        <Button variant="solid" size="md" onClick={onSwitchToLogin} className="w-full">
          Back to log in
        </Button>
      </div>
    );
  }

  if (step === "confirm") {
    return (
      <form onSubmit={handleConfirm} className="flex w-80 flex-col gap-3">
        <h1 className="font-heading text-lg font-semibold text-app-text">Reset your password</h1>
        <p className="border border-app-line bg-ai-soft px-3 py-2 text-xs text-ai">
          If that account exists, a reset link was logged. This is a dev environment with no real email
          transport: ask whoever is running the backend to check its server logs for a line starting{" "}
          <code>[dev-mail]</code> and copy the <code>token=</code> value from it.
        </p>
        <label className="flex flex-col gap-1 text-xs text-app-dim">
          Reset token
          <input
            required
            value={token}
            onChange={(e) => setToken(e.target.value)}
            className="border border-app-line bg-app-sunk px-2 py-1.5 text-sm text-app-text"
          />
        </label>
        <label className="flex flex-col gap-1 text-xs text-app-dim">
          New password
          <input
            type="password"
            required
            minLength={8}
            autoComplete="new-password"
            value={newPassword}
            onChange={(e) => setNewPassword(e.target.value)}
            className="border border-app-line bg-app-sunk px-2 py-1.5 text-sm text-app-text"
          />
        </label>
        {error && <p className="text-xs text-err">{error}</p>}
        <Button type="submit" variant="solid" size="md" disabled={submitting} className="w-full">
          {submitting ? "Resetting..." : "Set new password"}
        </Button>
        <button type="button" onClick={onSwitchToLogin} className="cursor-pointer self-start text-xs text-app-faint hover:text-app-dim">
          Back to log in
        </button>
      </form>
    );
  }

  return (
    <form onSubmit={handleRequest} className="flex w-80 flex-col gap-3">
      <h1 className="font-heading text-lg font-semibold text-app-text">Forgot your password?</h1>
      <label className="flex flex-col gap-1 text-xs text-app-dim">
        Email
        <input
          type="email"
          required
          autoComplete="email"
          value={email}
          onChange={(e) => setEmail(e.target.value)}
          className="border border-app-line bg-app-sunk px-2 py-1.5 text-sm text-app-text"
        />
      </label>
      {error && <p className="text-xs text-err">{error}</p>}
      <Button type="submit" variant="solid" size="md" disabled={submitting} className="w-full">
        {submitting ? "Sending..." : "Send reset link"}
      </Button>
      <button type="button" onClick={onSwitchToLogin} className="cursor-pointer self-start text-xs text-app-faint hover:text-app-dim">
        Back to log in
      </button>
    </form>
  );
}
