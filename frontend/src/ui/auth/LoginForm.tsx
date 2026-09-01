import { useState } from "react";
import { login } from "../api";
import { Button } from "../kit";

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
      <h1 className="font-heading text-lg font-semibold text-app-text">Log in</h1>
      {notice && <p className="border border-app-line bg-ai-soft px-3 py-2 text-xs text-ai">{notice}</p>}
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
          autoComplete="current-password"
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          className="border border-app-line bg-app-sunk px-2 py-1.5 text-sm text-app-text"
        />
      </label>
      {error && <p className="text-xs text-err">{error}</p>}
      <Button type="submit" variant="solid" size="md" disabled={submitting} className="w-full">
        {submitting ? "Logging in..." : "Log in"}
      </Button>
      <div className="flex justify-between text-xs text-app-faint">
        <button type="button" onClick={onSwitchToSignup} className="cursor-pointer hover:text-app-dim">
          Create an account
        </button>
        <button type="button" onClick={onSwitchToForgotPassword} className="cursor-pointer hover:text-app-dim">
          Forgot password?
        </button>
      </div>
    </form>
  );
}
