/* eslint-disable @typescript-eslint/no-explicit-any */
"use client";

import "./scout.css";
import { KnotoriousMark } from "@/components/KnotoriousBrand";
import { Button } from "@/components/ui/button";
import { Captcha } from "@/components/ui/captcha";
import { Input } from "@/components/ui/input";
import { Spinner } from "@/components/ui/spinner";
import { useAuth } from "@/contexts/AuthContext";
import { AlertTriangle } from "lucide-react";
import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { Suspense, useEffect, useState } from "react";

// Wrap the main content in a separate component that uses useSearchParams
function LoginContent() {
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);
  const [captchaValid, setCaptchaValid] = useState(false);
  const [sessionExpired, setSessionExpired] = useState(false);
  const [showMaintenance, setShowMaintenance] = useState(true);
  const { login } = useAuth();
  const router = useRouter();
  const searchParams = useSearchParams();
  const [deviceLimitData, setDeviceLimitData] = useState<{
    limit: number;
    active_devices: any[];
  } | null>(null);

  // Check if redirected due to session expiry
  useEffect(() => {
    if (searchParams.get("session") === "expired") {
      setSessionExpired(true);
    }
  }, [searchParams]);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError("");
    setDeviceLimitData(null);

    if (!captchaValid) {
      setError("Please complete the verification code");
      return;
    }

    setLoading(true);

    try {
      await login(email, password);
      router.push("/search");
    } catch (err: any) {
      // Check if it's a device limit error
      // ApiError has status and data properties
      if (err.status === 409 && err.data?.error === "device_limit_exceeded") {
        setDeviceLimitData(err.data);
      } else {
        setError(err instanceof Error ? err.message : "Login failed");
      }
    } finally {
      setLoading(false);
    }
  };

  const handleRevoke = async (sessionId: string) => {
    // No confirmation needed for smoother UX, or maybe just a quick one?
    // User said "they can logout from other device and then it logins automatically"
    // Let's keep confirmation to avoid accidental clicks, but make it auto-login after.
    if (!confirm("Are you sure you want to logout this device?")) return;

    try {
      setLoading(true);
      const { authService } = await import("@/services/auth.service");
      await authService.revokeSession({
        email,
        password,
        session_id: sessionId,
      });

      // Auto-login after revocation
      await login(email, password);
      router.push("/search");
    } catch (err: any) {
      alert(err.message || "Failed to revoke session");
      setLoading(false);
    }
  };

  return (
    <div className="login-page">
      {showMaintenance && (
        <div
          role="alertdialog"
          aria-modal="true"
          aria-labelledby="maintenance-title"
          className="fixed inset-0 z-50 flex items-center justify-center p-4"
          style={{ background: "rgba(4,8,24,.72)", backdropFilter: "blur(6px)" }}
          onClick={() => setShowMaintenance(false)}
        >
          <div
            className="w-full max-w-md rounded-2xl p-6 sm:p-8 text-center"
            style={{
              background: "linear-gradient(160deg, #141b3d 0%, #0a0f2b 100%)",
              border: "1px solid rgba(255,214,107,.55)",
              boxShadow: "0 0 60px rgba(255,180,60,.25), 0 24px 80px rgba(0,0,0,.6)",
            }}
            onClick={(e) => e.stopPropagation()}
          >
            <div
              className="mx-auto mb-4 flex h-14 w-14 items-center justify-center rounded-full"
              style={{ background: "rgba(255,180,60,.14)", border: "1px solid rgba(255,214,107,.5)" }}
            >
              <AlertTriangle size={28} color="#ffd66b" />
            </div>
            <h2 id="maintenance-title" className="text-xl sm:text-2xl font-extrabold text-white tracking-tight">
              Live Location Under Maintenance
            </h2>
            <p className="mt-3 text-sm sm:text-base font-bold leading-relaxed text-slate-200">
              We&apos;re improving the live location feature. It will reopen on{" "}
              <span style={{ color: "#ffd66b" }}>Dec 2, 10 PM</span>.
            </p>
            <p className="mt-2 text-sm font-semibold text-slate-400">
              Please support us — sorry for any inconvenience!
            </p>
            <Button
              onClick={() => setShowMaintenance(false)}
              className="mt-6 w-full font-bold"
              style={{ background: "linear-gradient(90deg,#0ea5e9,#7c3aed)", color: "#fff" }}
            >
              Got it, take me to login
            </Button>
          </div>
        </div>
      )}
      <div className="login-art" aria-hidden="true">
        <span className="login-scout">
          <svg className="scout-orbit" viewBox="0 0 180 64" focusable="false">
            <ellipse cx="90" cy="32" rx="85" ry="25" />
          </svg>
          <span className="scout-shell" />
          <svg className="scout-orbit scout-orbit-front" viewBox="0 0 180 64" focusable="false">
            <path d="M5 32a85 25 0 0 0 170 0" />
            <path className="scout-tracer" pathLength="100" d="M5 32a85 25 0 0 0 170 0" />
          </svg>
        </span>
      </div>
      <main className="login-layout">
        <div className="login-notice" role="note" style={{ borderColor: "rgba(255,214,107,.45)" }}>
          <div className="login-notice-title"><AlertTriangle size={16} /> Maintenance notice</div>
          <p style={{ fontWeight: 700 }}>Live Location returns <span style={{ color: "#ffd66b" }}>Dec 2, 10 PM</span>.</p>
        </div>
        <section className="login-panel" aria-labelledby="login-title">
          <div className="mb-6 flex justify-center"><KnotoriousMark size={52} /></div>
          <div className="login-heading">
            <h1 id="login-title">Welcome back</h1>
            <p>Sign in to access your search dashboard</p>
          </div>
          <div className="login-card">
          {/* Session Expired Warning */}
          {sessionExpired && !deviceLimitData && (
            <div className="bg-yellow-500/10 border border-yellow-500 text-yellow-400 p-4 rounded-lg mb-6">
              <h3 className="font-bold text-lg mb-1">Session Expired</h3>
              <p className="text-sm">
                Your session has expired. Please sign in again to continue.
              </p>
            </div>
          )}

          {deviceLimitData ? (
            <div className="space-y-4">
              <div className="bg-red-500/10 border border-red-500 text-red-400 p-4 rounded-lg">
                <h3 className="font-bold text-lg mb-1">Device Limit Reached</h3>
                <p className="text-sm">
                  You have reached your device limit of {deviceLimitData.limit}.
                  Please logout from one of your active devices to continue.
                </p>
              </div>

              <div className="space-y-3">
                <h4 className="text-sm font-medium text-gray-300">
                  Active Devices:
                </h4>
                {deviceLimitData.active_devices.map((device: any) => (
                  <div
                    key={device.id}
                    className="bg-[#2D1B4E] p-3 rounded border border-gray-600 flex justify-between items-center"
                  >
                    <div>
                      <div className="text-white text-sm font-medium">
                        {device.device_name}
                      </div>
                      <div className="text-xs text-gray-400">
                        {device.device_os} •{" "}
                        {device.location || "Unknown Location"}
                      </div>
                      <div className="text-xs text-gray-500 mt-0.5">
                        Last active:{" "}
                        {new Date(device.last_active).toLocaleDateString()}
                      </div>
                    </div>
                    <Button
                      onClick={() => handleRevoke(device.id)}
                      variant="destructive"
                      size="sm"
                      className="h-8 text-xs"
                      disabled={loading}
                    >
                      Logout
                    </Button>
                  </div>
                ))}
              </div>

              <Button
                onClick={() => setDeviceLimitData(null)}
                variant="outline"
                className="w-full mt-4 bg-transparent border-gray-600 text-white hover:bg-gray-700"
              >
                Cancel
              </Button>
            </div>
          ) : (
            <form onSubmit={handleSubmit} className="space-y-5">
              {error && (
                <div className="bg-red-500/10 border border-red-500 text-red-400 p-3 rounded-lg text-sm">
                  {error}
                </div>
              )}

              <div>
                <label htmlFor="login-email" className="block text-sm text-slate-200 mb-2">
                  Email
                </label>
                <Input
                  id="login-email"
                  type="email"
                  autoComplete="email"
                  value={email}
                  onChange={(e) => setEmail(e.target.value)}
                  className="login-input"
                  placeholder="your@email.com"
                  required
                  disabled={loading}
                />
              </div>

              <div>
                <label htmlFor="login-password" className="block text-sm text-slate-200 mb-2">
                  Password
                </label>
                <Input
                  id="login-password"
                  type="password"
                  autoComplete="current-password"
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  className="login-input"
                  placeholder="••••••••"
                  required
                  disabled={loading}
                />
              </div>

              <Captcha onVerify={setCaptchaValid} />

              <Button
                type="submit"
                className="login-submit"
                disabled={loading || !captchaValid}
              >
                {loading ? (
                  <>
                    <Spinner size="sm" className="mr-2" />
                    Signing in...
                  </>
                ) : (
                  "Sign In"
                )}
              </Button>
            </form>
          )}

          {!deviceLimitData && (
            <div className="mt-6 pt-6 border-t border-gray-700 space-y-3">
              <p className="text-center text-sm text-gray-400">
                Don&apos;t have an account?{" "}
                <Link
                  href="/request-access"
                  className="text-cyan-300 underline underline-offset-4 hover:text-cyan-100 transition-colors"
                >
                  Request Access
                </Link>
              </p>
            </div>
          )}
          </div>
        </section>
      </main>
    </div>
  );
}

// Default export with Suspense boundary for useSearchParams
export default function LoginPage() {
  return (
    <Suspense
      fallback={
        <div
          className="min-h-screen relative flex items-center justify-center bg-[#0a0515]"
          style={{
            background:
              "radial-gradient(circle at center, #1a0f2e 0%, #0a0515 100%)",
          }}
        >
          <div className="absolute top-1/2 left-1/2 -translate-x-1/2 -translate-y-1/2 w-80 h-80 bg-pink-500/20 blur-[100px]" />
          <div className="absolute inset-0 bg-[#0a0515]/60" />
          <Spinner size="lg" className="relative z-10" />
        </div>
      }
    >
      <LoginContent />
    </Suspense>
  );
}
