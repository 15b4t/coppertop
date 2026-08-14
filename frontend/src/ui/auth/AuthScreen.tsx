import { useState } from "react";
import { LoginForm } from "./LoginForm";
import { PasswordResetForm } from "./PasswordResetForm";
import { SignupForm } from "./SignupForm";

export interface AuthScreenProps {
  onAuthenticated: () => void;
}

type Mode = "login" | "signup" | "forgot";

/** Full-screen auth gate, replacing Phase 1's dev-stub (a hardcoded API
 * key baked into .env) with the real signup/login/password-reset flow
 * backend/internal/auth actually implements (architecture Δ5). This is
 * the first thing an unauthenticated visitor sees; ProjectDashboard is
 * the landing page once onAuthenticated fires. */
export function AuthScreen({ onAuthenticated }: AuthScreenProps) {
  const [mode, setMode] = useState<Mode>("login");
  const [notice, setNotice] = useState<string | null>(null);

  return (
    <div className="flex h-screen w-screen items-center justify-center bg-neutral-950 text-neutral-100">
      <div className="rounded-lg border border-neutral-800 bg-neutral-900 p-8">
        {mode === "login" && (
          <LoginForm
            notice={notice}
            onLoggedIn={onAuthenticated}
            onSwitchToSignup={() => {
              setNotice(null);
              setMode("signup");
            }}
            onSwitchToForgotPassword={() => {
              setNotice(null);
              setMode("forgot");
            }}
          />
        )}
        {mode === "signup" && (
          <SignupForm
            onSwitchToLogin={() => setMode("login")}
            onSignedUp={() => {
              setNotice("Account created. Log in below.");
              setMode("login");
            }}
          />
        )}
        {mode === "forgot" && <PasswordResetForm onSwitchToLogin={() => setMode("login")} />}
      </div>
    </div>
  );
}
