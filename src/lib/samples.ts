// Client-side generators for realistic sample PQR documents (Word, Excel, text).
// They produce real Office Open XML packages that Word and Excel can open.
import JSZip from "jszip";

export const MIME = {
  docx: "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
  xlsx: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
  pdf: "application/pdf",
  txt: "text/plain",
  csv: "text/csv",
} as const;

/** Content type sent to the presign endpoint (the server re-detects by magic bytes). */
export function mimeFor(name: string, browserType: string): string {
  const ext = name.toLowerCase().split(".").pop() ?? "";
  return (MIME as Record<string, string>)[ext] ?? browserType ?? "application/octet-stream";
}

const esc = (s: string) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");

const complaint = [
  "Asunto: Filtración en el techo y cobro duplicado de administración",
  "Nombre: Jorge Iván Restrepo",
  "Correo: jorge.restrepo@example.co",
  "Unidad: APT-1501",
  "Detalle: Desde el 12 de noviembre hay una filtración en el techo del baño principal que ya dañó el cielo raso. " +
    "Además, en la factura de octubre me cobraron dos veces la cuota de administración. Solicito la reparación por garantía " +
    "y la devolución del cobro duplicado.",
];

export async function sampleDocx(): Promise<File> {
  const zip = new JSZip();
  zip.file("[Content_Types].xml",
    `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
    `<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/>` +
    `<Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`);
  zip.file("_rels/.rels",
    `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
    `<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`);
  const paras = ["Bogotá D.C., 9 de diciembre de 2026", "Señores Administración Conjunto Altos del Río", ...complaint, "Cordialmente,", "Jorge Iván Restrepo"]
    .map((p) => `<w:p><w:r><w:t xml:space="preserve">${esc(p)}</w:t></w:r></w:p>`).join("");
  zip.file("word/document.xml",
    `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>${paras}</w:body></w:document>`);
  const blob = await zip.generateAsync({ type: "blob", mimeType: MIME.docx, compression: "DEFLATE" });
  return new File([blob], "queja-filtracion.docx", { type: MIME.docx });
}

export async function sampleXlsx(): Promise<File> {
  const rows = [
    ["Campo", "Valor"],
    ["Nombre", "Carlos Andrés Rojas"],
    ["Correo", "carlos.rojas@example.co"],
    ["Unidad", "APT-0803"],
    ["Asunto", "Disputa de cobro de intereses de mora"],
    ["Detalle", "Pagué la cuota de octubre a tiempo y me cobraron intereses de mora. Solicito la reversión."],
    ["Periodo", "Concepto", "Valor COP"],
    ["2026-10", "Cuota de administración", "430000"],
    ["2026-10", "Intereses de mora", "8600"],
  ];
  const shared: string[] = [];
  const index = new Map<string, number>();
  const cell = (v: string, ref: string) => {
    if (/^\d+$/.test(v)) return `<c r="${ref}"><v>${v}</v></c>`;
    if (!index.has(v)) { index.set(v, shared.length); shared.push(v); }
    return `<c r="${ref}" t="s"><v>${index.get(v)}</v></c>`;
  };
  const sheetRows = rows.map((r, i) => `<row r="${i + 1}">${r.map((v, j) => cell(v, `${String.fromCharCode(65 + j)}${i + 1}`)).join("")}</row>`).join("");
  const main = "http://schemas.openxmlformats.org/spreadsheetml/2006/main";
  const rel = "http://schemas.openxmlformats.org/officeDocument/2006/relationships";
  const zip = new JSZip();
  zip.file("[Content_Types].xml",
    `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
    `<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/>` +
    `<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>` +
    `<Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>` +
    `<Override PartName="/xl/sharedStrings.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sharedStrings+xml"/></Types>`);
  zip.file("_rels/.rels",
    `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
    `<Relationship Id="rId1" Type="${rel}/officeDocument" Target="xl/workbook.xml"/></Relationships>`);
  zip.file("xl/workbook.xml",
    `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><workbook xmlns="${main}" xmlns:r="${rel}"><sheets><sheet name="Disputa" sheetId="1" r:id="rId1"/></sheets></workbook>`);
  zip.file("xl/_rels/workbook.xml.rels",
    `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
    `<Relationship Id="rId1" Type="${rel}/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="${rel}/sharedStrings" Target="sharedStrings.xml"/></Relationships>`);
  zip.file("xl/worksheets/sheet1.xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><worksheet xmlns="${main}"><sheetData>${sheetRows}</sheetData></worksheet>`);
  zip.file("xl/sharedStrings.xml",
    `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><sst xmlns="${main}" count="${shared.length}" uniqueCount="${shared.length}">${shared.map((s) => `<si><t>${esc(s)}</t></si>`).join("")}</sst>`);
  const blob = await zip.generateAsync({ type: "blob", mimeType: MIME.xlsx, compression: "DEFLATE" });
  return new File([blob], "disputa-cartera.xlsx", { type: MIME.xlsx });
}

export function sampleTxt(): File {
  const text = [
    "Asunto: Queja por maltrato del personal de portería",
    "Nombre: Luisa Fernanda Patiño",
    "Correo: luisa.patino@example.co",
    "Unidad: APT-0402",
    "Detalle: El guarda del turno nocturno del 3 de diciembre tuvo un trato grosero con mi familia y se negó a recibir un domicilio. " +
      "Es la segunda vez que ocurre y solicito una respuesta formal.",
  ].join("\n");
  return new File([text], "queja-porteria.txt", { type: MIME.txt });
}

export function download(file: File) {
  const url = URL.createObjectURL(file);
  const a = document.createElement("a");
  a.href = url;
  a.download = file.name;
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

/** A "wrong file": a forwarded meme. It has a sender, so it is ingested, then classified as not a PQR. */
export function sampleMeme(): File {
  const text = [
    "Correo: pedro.perez@example.co",
    "Asunto: FW: jajaja mira esto",
    "Cuando por fin es viernes y el jefe dice una cosita más jajaja",
    "Envíalo a tu amigo que siempre llega tarde #memes #viernes",
  ].join("\n");
  return new File([text], "meme-reenviado.txt", { type: "text/plain" });
}

/** A blank scan / near-empty file: deleted on arrival without using a credit. */
export function sampleBlank(): File {
  return new File(["   \n  ok  \n\n"], "escaneo-en-blanco.txt", { type: "text/plain" });
}
