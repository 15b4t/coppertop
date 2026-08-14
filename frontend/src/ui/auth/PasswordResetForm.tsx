import { useState } from "react";
import { confirmPasswordReset, requestPasswordReset } from "../api";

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
        <h1 className="text-lg font-medium text-neutral-100">Password reset</h1>
        <p className="text-sm text-neutral-300">Your password has been updated. You can log in with it now.</p>
        <button
          type="button"
          onClick={onSwitchToLogin}
          className="rounded bg-blue-700 px-3 py-1.5 text-sm font-medium text-white hover:bg-blue-600"
        >
          Back to log in
        </button>
      </div>
    );
  }

  if (step === "confirm") {
    return (
      <form onSubmit={handleConfirm} className="flex w-80 flex-col gap-3">
        <h1 className="text-lg font-medium text-neutral-100">Reset your password</h1>
        <p className="rounded bg-blue-900/30 px-3 py-2 text-xs text-blue-200">
          If that account exists, a reset link was logged. This is a dev environment with no real email
          transport: ask whoever is running the backend to check its server logs for a line starting{" "}
          <code className="text-blue-100">[dev-mail]</code> and copy the <code className="text-blue-100">token=</code>{" "}
          value from it.
        </p>
        <label className="flex flex-col gap-1 text-xs text-neutral-400">
          Reset token
          <input
            required
            value={token}
            onChange={(e) => setToken(e.target.value)}
            className="rounded border border-neutral-700 bg-neutral-800 px-2 py-1.5 text-sm text-neutral-100"
          />
        </label>
        <label className="flex flex-col gap-1 text-xs text-neutral-400">
          New password
          <input
            type="password"
            required
            minLength={8}
            autoComplete="new-password"
            value={newPassword}
            onChange={(e) => setNewPassword(e.target.value)}
            className="rounded border border-neutral-700 bg-neutral-800 px-2 py-1.5 text-sm text-neutral-100"
          />
        </label>
        {error && <p className="text-xs text-red-400">{error}</p>}
        <button
          type="submit"
          disabled={submitting}
          className="rounded bg-blue-700 px-3 py-1.5 text-sm font-medium text-white hover:bg-blue-600 disabled:opacity-60"
        >
          {submitting ? "Resetting..." : "Set new password"}
        </button>
        <button type="button" onClick={onSwitchToLogin} className="self-start text-xs text-neutral-500 hover:text-neutral-300">
          Back to log in
        </button>
      </form>
    );
  }

  return (
    <form onSubmit={handleRequest} className="flex w-80 flex-col gap-3">
      <h1 className="text-lg font-medium text-neutral-100">Forgot your password?</h1>
      <label className="flex flex-col gap-1 text-xs text-neutral-400">
        Email
        <input
          type="email"
          required
          autoComplete="email"
          value={email}
          onChange={(e) => setEmail(e.target.value)}
          className="rounded border border-neutral-700 bg-neutral-800 px-2 py-1.5 text-sm text-neutral-100"
        />
      </label>
      {error && <p className="text-xs text-red-400">{error}</p>}
      <button
        type="submit"
        disabled={submitting}
        className="rounded bg-blue-700 px-3 py-1.5 text-sm font-medium text-white hover:bg-blue-600 disabled:opacity-60"
      >
        {submitting ? "Sending..." : "Send reset link"}
      </button>
      <button type="button" onClick={onSwitchToLogin} className="self-start text-xs text-neutral-500 hover:text-neutral-300">
        Back to log in
      </button>
    </form>
  );
}
