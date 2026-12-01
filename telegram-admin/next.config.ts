import type { NextConfig } from "next";
const target = process.env.BOT_ADMIN_API_ORIGIN || "http://127.0.0.1:8092";
// React's development debugging uses eval; production keeps the stricter policy.
const scriptPolicy = process.env.NODE_ENV === "development"
  ? "'self' 'unsafe-inline' 'unsafe-eval'"
  : "'self' 'unsafe-inline'";
const parsed = new URL(target);
if (parsed.protocol !== "http:" || !["127.0.0.1", "localhost"].includes(parsed.hostname) || parsed.username || parsed.password || parsed.pathname !== "/" || parsed.search || parsed.hash) {
  throw new Error("BOT_ADMIN_API_ORIGIN must be a local HTTP origin");
}
const config: NextConfig = {
  output: "standalone",
  async rewrites() { return [{ source: "/admin-api/:path*", destination: `${target}/admin-api/:path*` }]; },
  async headers() { return [{ source: "/:path*", headers: [
    { key: "X-Frame-Options", value: "DENY" },
    { key: "X-Content-Type-Options", value: "nosniff" },
    { key: "Referrer-Policy", value: "no-referrer" },
    { key: "Content-Security-Policy", value: `default-src 'self'; script-src ${scriptPolicy}; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'` },
    { key: "Cache-Control", value: "no-store" },
  ] }]; },
};
export default config;
