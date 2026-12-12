import type { Metadata, Viewport } from "next";
import "./globals.css";
import { LanguageProvider } from "@/components/LanguageProvider";
import { CookieBanner } from "@/components/Footer";

export const metadata: Metadata = {
  title: "PQR Audit · Automatización y cumplimiento de PQR (Ley 1755)",
  description:
    "Plataforma B2B que clasifica, enruta e investiga PQR (Peticiones, Quejas, Reclamos y Recursos) con herramientas MCP y control de términos legales en Colombia.",
};

export const viewport: Viewport = { width: "device-width", initialScale: 1, themeColor: "#4f46e5" };

export default function RootLayout({ children }: LayoutProps<"/">) {
  return (
    <html lang="es-CO" className="h-full antialiased">
      <body className="min-h-full">
        <LanguageProvider>
          {children}
          <CookieBanner />
        </LanguageProvider>
      </body>
    </html>
  );
}
