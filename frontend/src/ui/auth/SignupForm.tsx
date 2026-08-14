import { useState } from "react";
import { signup } from "../api";

export interface SignupFormProps {
  /** Signup only creates the account (internal/auth.Signup's own doc
   * comment: "the account can log in immediately -- verification gates
   * nothing functionally in this phase"), so the natural next step is
   * logging in, not landing in the app directly. */
  onSignedUp: () => void;
  onSwitchToLogin: () => void;
}

export function SignupForm({ onSignedUp, onSwitchToLogin }: SignupFormProps) {
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    setSubmitting(true);
    try {
      await signup(email, password);
      onSignedUp();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <form onSubmit={handleSubmit} className="flex w-80 flex-col gap-3">
      <h1 className="text-lg font-medium text-neutral-100">Create an account</h1>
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
      <label className="flex flex-col gap-1 text-xs text-neutral-400">
        Password
        <input
          type="password"
          required
          minLength={8}
          autoComplete="new-password"
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          className="rounded border border-neutral-700 bg-neutral-800 px-2 py-1.5 text-sm text-neutral-100"
        />
      </label>
      {error && <p className="text-xs text-red-400">{error}</p>}
      <button
        type="submit"
        disabled={submitting}
        className="rounded bg-blue-700 px-3 py-1.5 text-sm font-medium text-white hover:bg-blue-600 disabled:opacity-60"
      >
        {submitting ? "Creating account..." : "Create account"}
      </button>
      <button type="button" onClick={onSwitchToLogin} className="self-start text-xs text-neutral-500 hover:text-neutral-300">
        Already have an account? Log in
      </button>
    </form>
  );
}
