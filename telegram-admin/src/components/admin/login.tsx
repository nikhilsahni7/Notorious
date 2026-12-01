import { useState } from "react";
import { ShieldCheck } from "lucide-react";
import { api } from "@/lib/api";
import { errText } from "./shared";

export function Login({ onLogin }: { onLogin: (id: string) => void }) {
  const [id, setId] = useState("");
  const [challenge, setChallenge] = useState("");
  const [code, setCode] = useState("");
  const [message, setMessage] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  async function submit(e: React.FormEvent) {
    e.preventDefault();
    setError("");
    setBusy(true);
    try {
      if (!challenge) {
        const r = await api<{ challenge: string; message: string }>(
          "login/start",
          { method: "POST", body: JSON.stringify({ admin_id: id.trim() }) },
        );
        setChallenge(r.challenge);
        setMessage(r.message);
      } else {
        const r = await api<{ admin_id: string }>("login/verify", {
          method: "POST",
          body: JSON.stringify({ challenge, code: code.trim() }),
        });
        onLogin(r.admin_id);
      }
    } catch (e) {
      setError(errText(e));
    } finally {
      setBusy(false);
    }
  }
  return (
    <main className="login-wrap">
      <div className="login-card">
        <div className="brand-mark">
          <ShieldCheck size={22} />
        </div>
        <p className="eyebrow">TRACING BOT · ADMIN</p>
        <h1>Sign in to your workspace</h1>
        <p className="muted">
          Manage your bot with a one-time code sent to your administrator
          account on Telegram.
        </p>
        <form onSubmit={submit} className="stack">
          {error && (
            <div className="notice error" role="alert">
              {error}
            </div>
          )}
          {message && <div className="notice">{message}</div>}
          {!challenge ? (
            <label className="field">
              Telegram administrator ID
              <input
                autoFocus
                inputMode="numeric"
                value={id}
                onChange={(e) => setId(e.target.value)}
                placeholder="Your numeric Telegram ID"
                required
              />
            </label>
          ) : (
            <label className="field">
              One-time code
              <input
                autoFocus
                inputMode="numeric"
                autoComplete="one-time-code"
                maxLength={8}
                value={code}
                onChange={(e) => setCode(e.target.value)}
                placeholder="8-digit code"
                required
              />
            </label>
          )}
          <button className="btn primary wide" disabled={busy}>
            {busy ? "Please wait…" : challenge ? "Sign in" : "Send code"}
          </button>
          {challenge && (
            <button
              type="button"
              className="link"
              onClick={() => {
                setChallenge("");
                setMessage("");
                setError("");
                setCode("");
              }}
            >
              Use a different ID
            </button>
          )}
        </form>
        <p className="footnote">
          <ShieldCheck size={14} /> Only configured bot administrators can sign
          in.
        </p>
      </div>
    </main>
  );
}
