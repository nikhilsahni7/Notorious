import type { Metadata } from "next";
import "@fontsource/inter/400.css";
import "./globals.css";
export const metadata: Metadata = { title: "Tracing Bot · Admin", description: "Private bot administration" };
export default function RootLayout({ children }: Readonly<{ children: React.ReactNode }>) { return <html lang="en"><body>{children}</body></html>; }
