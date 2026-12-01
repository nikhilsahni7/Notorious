"use client";

import { LoginMaintenance, LOGIN_MAINTENANCE_ENABLED } from "@/components/maintenance/LoginMaintenance";
import { KnotoriousBrand } from "@/components/KnotoriousBrand";
import { Button } from "@/components/ui/button";
import { Captcha } from "@/components/ui/captcha";
import { Input } from "@/components/ui/input";
import { Spinner } from "@/components/ui/spinner";
import { useAuth } from "@/contexts/AuthContext";
import { Lock, Mail, Shield } from "lucide-react";
import { useRouter } from "next/navigation";
import { useState } from "react";

export default function AdminLogin() {
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const [captchaValid, setCaptchaValid] = useState(false);
  const { login } = useAuth();
  const router = useRouter();

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError("");

    if (!captchaValid) {
      setError("Please complete the verification code");
      return;
    }

    setLoading(true);

    try {
      await login(email, password);
      const storedUser = localStorage.getItem("knotorious_user");
      if (storedUser) {
        const user = JSON.parse(storedUser);
        if (user.role === "admin") {
          router.push("/admin");
        } else {
          setError("Access denied. Admin credentials required.");
          localStorage.removeItem("knotorious_token");
          localStorage.removeItem("knotorious_user");
        }
      }
    } catch (err) {
      setError(
        err instanceof Error ? err.message : "Invalid admin credentials"
      );
    } finally {
      setLoading(false);
    }
  };

  if (LOGIN_MAINTENANCE_ENABLED) return <LoginMaintenance />;

  return (
    <div className="min-h-screen bg-gradient-to-br from-[#1a0f2e] via-[#2D1B4E] to-[#1a0f2e] flex items-center justify-center p-4">
      <div className="w-full max-w-md">
        <div className="text-center mb-8">
          <KnotoriousBrand subtitle="Administrator portal" size="lg" className="mb-6 justify-center" />
          <h1 className="text-3xl font-bold text-white mb-2">Admin Access</h1>
          <p className="text-gray-400">
            Secure admin portal - Authorized personnel only
          </p>
        </div>

        <div className="bg-[#1a0f2e] rounded-lg border border-purple-500/30 p-8 shadow-2xl">
          <form onSubmit={handleSubmit} className="space-y-6">
            {error && (
              <div className="bg-red-500/10 border border-red-500 text-red-400 p-3 rounded-lg text-sm">
                {error}
              </div>
            )}

            <div>
              <label className="block text-sm font-medium text-gray-300 mb-2">
                Admin Email
              </label>
              <div className="relative">
                <Mail className="absolute left-3 top-1/2 transform -translate-y-1/2 text-gray-500 w-5 h-5" />
                <Input
                  type="email"
                  value={email}
                  onChange={(e) => setEmail(e.target.value)}
                  className="pl-10 bg-[#2D1B4E] border-purple-500/30 text-white focus:border-purple-500"
                  placeholder="admin@example.com"
                  required
                  disabled={loading}
                />
              </div>
            </div>

            <div>
              <label className="block text-sm font-medium text-gray-300 mb-2">
                Password
              </label>
              <div className="relative">
                <Lock className="absolute left-3 top-1/2 transform -translate-y-1/2 text-gray-500 w-5 h-5" />
                <Input
                  type="password"
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  className="pl-10 bg-[#2D1B4E] border-purple-500/30 text-white focus:border-purple-500"
                  placeholder="••••••••"
                  required
                  disabled={loading}
                />
              </div>
            </div>

            <Captcha onVerify={setCaptchaValid} />

            <Button
              type="submit"
              className="w-full bg-purple-500 hover:bg-purple-600 text-white h-11 text-base"
              disabled={loading || !captchaValid}
            >
              {loading ? (
                <>
                  <Spinner size="sm" className="mr-2" />
                  Authenticating...
                </>
              ) : (
                <>
                  <Shield className="w-5 h-5 mr-2" />
                  Admin Sign In
                </>
              )}
            </Button>
          </form>

          <div className="mt-6 pt-6 border-t border-gray-700">
            <p className="text-center text-sm text-gray-400">
              Regular user?{" "}
              <button
                onClick={() => router.push("/login")}
                className="text-purple-400 hover:text-purple-300 font-medium"
              >
                Sign in here
              </button>
            </p>
          </div>
        </div>

        <div className="mt-6 text-center text-xs text-gray-500">
          <p>This is a secure area. All access attempts are logged.</p>
        </div>
      </div>
    </div>
  );
}
