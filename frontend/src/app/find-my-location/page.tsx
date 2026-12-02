"use client";

import { KnotoriousBrand } from "@/components/KnotoriousBrand";
import { ArrowLeft, ArrowRight, BellRing, MapPin, Phone, Radar } from "lucide-react";
import Link from "next/link";
import { useState } from "react";

export default function FindMyLocationPage() {
  const [phone, setPhone] = useState("");
  const [error, setError] = useState("");
  const [requestedFor, setRequestedFor] = useState<string | null>(null);

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    const digits = phone.replace(/\D/g, "");
    if (digits.length < 10) {
      setError("Please enter a valid phone number with at least 10 digits.");
      return;
    }
    setError("");
    setRequestedFor(digits);
  };

  const handleReset = () => {
    setRequestedFor(null);
    setPhone("");
    setError("");
  };

  return (
    <main className="min-h-screen bg-[#040f25] px-4 py-6 text-slate-100 md:px-6">
      <div className="mx-auto max-w-6xl">
        <header className="flex flex-wrap items-center justify-between gap-4 rounded-2xl border border-sky-900/50 bg-[#0a1c38]/90 px-5 py-4 shadow-lg shadow-black/20 backdrop-blur">
          <KnotoriousBrand subtitle="Location" />
          <Link href="/search" className="inline-flex items-center gap-2 rounded-lg border border-sky-800/70 px-3 py-2 text-sm text-sky-200 transition-colors hover:bg-sky-900/40 focus-visible:outline focus-visible:outline-2 focus-visible:outline-sky-300">
            <ArrowLeft className="h-4 w-4" aria-hidden="true" /> Back to search
          </Link>
        </header>

        <section className="relative mt-6 overflow-hidden rounded-2xl border border-sky-900/50 bg-gradient-to-br from-[#0a1c38] via-[#0a1a36] to-[#0b1230] shadow-xl shadow-black/30">
          <div aria-hidden="true" className="pointer-events-none absolute -top-24 right-10 h-64 w-64 rounded-full bg-sky-500/10 blur-3xl" />
          <div aria-hidden="true" className="pointer-events-none absolute -bottom-28 left-1/4 h-72 w-72 rounded-full bg-indigo-500/10 blur-3xl" />
          <div className="relative grid items-center gap-6 px-6 py-10 md:grid-cols-2 md:gap-12 md:px-12 md:py-16">
            <div className="order-2 md:order-1">
              <span className="inline-flex items-center gap-2 rounded-full border border-amber-300/40 bg-amber-400/10 px-3 py-1 text-xs font-semibold text-amber-200">
                <span className="relative flex h-1.5 w-1.5">
                  <span className="absolute inline-flex h-full w-full animate-ping rounded-full bg-amber-300 opacity-75" />
                  <span className="relative inline-flex h-1.5 w-1.5 rounded-full bg-amber-300" />
                </span>
                Coming soon
              </span>
              <h1 className="mt-5 bg-gradient-to-r from-white via-sky-100 to-sky-300 bg-clip-text text-3xl font-extrabold tracking-tight text-transparent md:text-4xl">
                Find my location
              </h1>
              <p className="mt-4 max-w-md text-sm leading-6 text-slate-300">
                Live location lookup is almost here. Drop a phone number below and we&apos;ll show you a preview of what&apos;s coming — full tracing opens soon.
              </p>

              {requestedFor === null ? (
                <form onSubmit={handleSubmit} className="mt-6 max-w-md" noValidate>
                  <label htmlFor="locate-phone" className="mb-2 block text-xs font-semibold uppercase tracking-wider text-slate-400">
                    Phone number
                  </label>
                  <div className="flex flex-col gap-3 sm:flex-row">
                    <div className="relative flex-1">
                      <Phone className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-slate-500" aria-hidden="true" />
                      <input
                        id="locate-phone"
                        type="tel"
                        inputMode="tel"
                        autoComplete="tel"
                        value={phone}
                        onChange={(e) => setPhone(e.target.value)}
                        placeholder="Enter mobile number"
                        className="w-full rounded-xl border border-sky-800/70 bg-[#071631] py-3 pl-10 pr-3 text-sm text-white placeholder:text-slate-500 focus:border-sky-400 focus:outline-none focus:ring-2 focus:ring-sky-500/40"
                      />
                    </div>
                    <button
                      type="submit"
                      className="inline-flex items-center justify-center gap-2 rounded-xl bg-gradient-to-r from-sky-500 to-indigo-500 px-5 py-3 text-sm font-bold text-white shadow-lg shadow-sky-900/40 transition-transform hover:scale-[1.02] focus-visible:outline focus-visible:outline-2 focus-visible:outline-sky-300 active:scale-[0.99]"
                    >
                      <Radar className="h-4 w-4" aria-hidden="true" /> Locate
                    </button>
                  </div>
                  {error !== "" && (
                    <p role="alert" className="mt-2 text-sm font-medium text-red-300">{error}</p>
                  )}
                </form>
              ) : (
                <div role="status" className="mt-6 max-w-md rounded-xl border border-amber-300/40 bg-amber-400/10 p-5 text-left shadow-lg shadow-black/20">
                  <div className="flex items-start gap-3">
                    <span className="mt-0.5 flex h-9 w-9 shrink-0 items-center justify-center rounded-full border border-amber-300/50 bg-amber-400/15">
                      <BellRing className="h-4 w-4 text-amber-200" aria-hidden="true" />
                    </span>
                    <div>
                      <h2 className="text-base font-extrabold text-white">Coming soon — we&apos;re working on it!</h2>
                      <p className="mt-1 text-sm leading-6 text-slate-300">
                        Live tracing for <span className="font-bold text-amber-200">+{requestedFor}</span> isn&apos;t live yet.
                        We&apos;ll notify you the moment it opens.
                      </p>
                      <div className="mt-4 flex flex-wrap gap-3">
                        <button
                          type="button"
                          onClick={handleReset}
                          className="rounded-lg border border-sky-700/70 px-4 py-2 text-sm font-semibold text-sky-200 transition-colors hover:bg-sky-900/40 focus-visible:outline focus-visible:outline-2 focus-visible:outline-sky-300"
                        >
                          Try another number
                        </button>
                        <Link
                          href="/search"
                          className="inline-flex items-center gap-2 rounded-lg bg-sky-500 px-4 py-2 text-sm font-bold text-slate-950 transition-colors hover:bg-sky-400 focus-visible:outline focus-visible:outline-2 focus-visible:outline-sky-300"
                        >
                          Back to search <ArrowRight className="h-4 w-4" aria-hidden="true" />
                        </Link>
                      </div>
                    </div>
                  </div>
                </div>
              )}
            </div>

            <div aria-hidden="true" className="order-1 flex min-h-56 items-center justify-center md:order-2 md:min-h-80">
              <div className="relative flex h-56 w-56 items-center justify-center rounded-full border border-sky-800/40 bg-[#071a33] shadow-[0_0_80px_rgba(56,189,248,0.12)] md:h-72 md:w-72">
                <div className="absolute inset-0 animate-ping rounded-full border border-sky-500/20 [animation-duration:2.8s]" />
                <div className="absolute inset-6 rounded-full border border-sky-800/50" />
                <div className="absolute inset-12 rounded-full border border-sky-700/40 bg-sky-500/5" />
                <div className="relative flex h-20 w-20 items-center justify-center rounded-2xl border border-red-400/30 bg-gradient-to-br from-[#2c1b36] to-[#1d1226] text-red-400 shadow-lg shadow-black/30 motion-safe:animate-[location-pin_2.4s_ease-in-out_infinite]">
                  <MapPin className="h-10 w-10" />
                </div>
              </div>
            </div>
          </div>
        </section>
      </div>
    </main>
  );
}
