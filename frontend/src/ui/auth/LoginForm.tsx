import { useState } from "react";
import { login } from "../api";

export interface LoginFormProps {
  onLoggedIn: () => void;
  onSwitchToSignup: () => void;
  onSwitchToForgotPassword: () => void;
  /** Shown once, e.g. right after signup ("account created, log in below")
   * or after a session expired elsewhere in the app. */
  notice?: string | null;
}

export function LoginForm({ onLoggedIn, onSwitchToSignup, onSwitchToForgotPassword, notice }: LoginFormProps) {
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    setSubmitting(true);
    try {
      await login(email, password);
      onLoggedIn();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <form onSubmit={handleSubmit} className="flex w-80 flex-col gap-3">
      <h1 className="text-lg font-medium text-neutral-100">Log in</h1>
      {notice && <p className="rounded bg-blue-900/30 px-3 py-2 text-xs text-blue-200">{notice}</p>}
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
          autoComplete="current-password"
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
        {submitting ? "Logging in..." : "Log in"}
      </button>
      <div className="flex justify-between text-xs text-neutral-500">
        <button type="button" onClick={onSwitchToSignup} className="hover:text-neutral-300">
          Create an account
        </button>
        <button type="button" onClick={onSwitchToForgotPassword} className="hover:text-neutral-300">
          Forgot password?
        </button>
      </div>
    </form>
  );
}
