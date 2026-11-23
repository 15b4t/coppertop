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
 * backend/internal/auth actually implements (docs/history/plan/phase_02.md). This is
 * the first thing an unauthenticated visitor sees; ProjectDashboard is
 * the landing page once onAuthenticated fires. */
export function AuthScreen({ onAuthenticated }: AuthScreenProps) {
  const [mode, setMode] = useState<Mode>("login");
  const [notice, setNotice] = useState<string | null>(null);

  return (
    <div className="flex h-screen w-screen flex-col items-center justify-center gap-8 bg-app-bg text-app-text">
      <span className="font-heading text-[15px] font-semibold tracking-[.13em] text-app-text uppercase">
        coppertop
      </span>
      <div className="border border-app-line bg-app-panel p-8">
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
