import type { Metadata, Viewport } from "next";
import "./globals.css";

export const metadata: Metadata = {
  title: "pqr-mcp-audit · Headless PQR automation for LatAm",
  description:
    "Webhook-first B2B SaaS that classifies, routes and investigates PQR (Peticiones, Quejas y Reclamos) with MCP tools and Colombian legal SLA tracking.",
};

export const viewport: Viewport = { width: "device-width", initialScale: 1, themeColor: "#4f46e5" };

export default function RootLayout({ children }: LayoutProps<"/">) {
  return (
    <html lang="en" className="h-full antialiased">
      <body className="min-h-full">{children}</body>
    </html>
  );
}
