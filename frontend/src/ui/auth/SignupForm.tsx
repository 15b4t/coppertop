import { useState } from "react";
import { signup } from "../api";
import { Button } from "../kit";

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
      <h1 className="font-heading text-lg font-semibold text-app-text">Create an account</h1>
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
      <label className="flex flex-col gap-1 text-xs text-app-dim">
        Password
        <input
          type="password"
          required
          minLength={8}
          autoComplete="new-password"
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          className="border border-app-line bg-app-sunk px-2 py-1.5 text-sm text-app-text"
        />
      </label>
      {error && <p className="text-xs text-err">{error}</p>}
      <Button type="submit" variant="solid" size="md" disabled={submitting} className="w-full">
        {submitting ? "Creating account..." : "Create account"}
      </Button>
      <button type="button" onClick={onSwitchToLogin} className="cursor-pointer self-start text-xs text-app-faint hover:text-app-dim">
        Already have an account? Log in
      </button>
    </form>
  );
}
