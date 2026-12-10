import type { Metadata } from "next";

export const metadata: Metadata = {
  title: "Consulta de PQR · estado y respuesta",
  description: "Consulte el estado de su petición, queja o reclamo y la respuesta oficial con su número de radicado y PIN.",
  robots: { index: false, follow: false },
};

export default function ConsultaLayout({ children }: LayoutProps<"/consulta">) {
  return <div lang="es">{children}</div>;
}
