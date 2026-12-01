"use client";

import { AlertTriangle } from "lucide-react";
import { useState } from "react";

// Disable this flag to reopen the website sign-in screens.
export const LOGIN_MAINTENANCE_ENABLED = true;

export function LoginMaintenance() {
  const [showWait, setShowWait] = useState(false);
  return (
    <main className="fixed inset-0 z-50 flex items-center justify-center p-4" style={{ background: "#080e21" }}>
      <section aria-labelledby="maintenance-title" aria-describedby="maintenance-description" className="w-full max-w-md rounded-2xl p-6 text-center sm:p-8" style={{ background: "linear-gradient(160deg, #141b3d 0%, #0a0f2b 100%)", border: "1px solid rgba(255,214,107,.55)", boxShadow: "0 0 60px rgba(255,180,60,.18), 0 24px 80px rgba(0,0,0,.6)" }}>
        <div className="mx-auto mb-4 flex h-14 w-14 items-center justify-center rounded-full" style={{ background: "rgba(255,180,60,.14)", border: "1px solid rgba(255,214,107,.5)" }}><AlertTriangle size={28} color="#ffd66b" aria-hidden="true" /></div>
        <h1 id="maintenance-title" className="text-xl font-extrabold tracking-tight text-white sm:text-2xl">Sign-in temporarily unavailable</h1>
        <p id="maintenance-description" className="mt-3 text-sm font-bold leading-relaxed text-slate-200 sm:text-base">Live Location is under maintenance. Sign-in is temporarily paused and is expected to reopen on <span style={{ color: "#ffd66b" }}>Dec 2, 10 PM IST</span>.</p>
        <p className="mt-2 text-sm font-semibold text-slate-400">Sorry for the inconvenience, and thank you for your patience.</p>
        <button type="button" onClick={() => setShowWait(true)} className="mt-6 h-11 w-full rounded-lg font-bold text-white" style={{ background: "linear-gradient(90deg,#0ea5e9,#7c3aed)" }}>Go to login</button>
        <p role="status" aria-live="polite" className="mt-3 min-h-5 text-sm text-slate-300">{showWait ? "Please wait — sign-in will be available after maintenance." : ""}</p>
      </section>
    </main>
  );
}
