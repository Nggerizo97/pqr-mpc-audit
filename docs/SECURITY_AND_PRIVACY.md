# Security and Privacy · Seguridad y Privacidad

**English** · [Español](#español)

This document describes how `pqr-mpc-audit` protects the personal data in the PQRs it processes, how long each kind of
data is kept, and the role the service plays under Colombian Law 1581 of 2012. It describes what the code and the
infrastructure in this repository do. Legal statements are a technical summary, not legal advice: have counsel confirm
them for your contracts.

## English

### 1. Amazon Bedrock: no training, no retention

Classification, drafting and objection reviews use Amazon Bedrock (`amazon.nova-lite-v1:0`) in the service's own AWS
account (us-east-1), behind a Bedrock Guardrail.

- Under the AWS Service Terms for Amazon Bedrock (Section 50 at the time of writing; AWS renumbers the terms, so check
  the current text) and the Bedrock data-protection documentation, AWS does **not** use prompts or completions to train
  Amazon or third-party models, does not share them with model providers, and does not store or log them as part of
  serving the request.
- Bedrock **model invocation logging** is off by default and this stack never turns it on. Keep it off: if it is enabled
  in the account, prompts are written to the logging destination you choose.
- Everything the model reads is first passed through the PII masking pipeline (section 2), wrapped as untrusted data and
  screened by the guardrail.

### 2. Data minimization and encryption

**PII masking before Bedrock (`backend-go/internal/privacy`).** `SanitizePII` runs on every piece of untrusted text before
it reaches the model (the single `guarded()` choke point in `internal/ai/bedrock.go`): the PQR text, objections, the
response being disputed and MCP tool results. Precompiled patterns replace:

| Data | Placeholder | How it is recognised |
|---|---|---|
| Email addresses | `[EMAIL_REDACTED]` | address syntax |
| Colombian and E.164 phones (mobile 3xx, landline 60x, `+57`, E.164 `+[1-9]...`, labelled 7-digit numbers) | `[PHONE_REDACTED]` | shape, E.164 prefix, or a "tel/cel/WhatsApp" label |
| National IDs (cédula, NIT, T.I., C.E., passport) | `[ID_REDACTED]` | an ID keyword, or the NIT shape `900.123.456-7` |
| Bank accounts and card numbers | `[ACCOUNT_REDACTED]` | an account/card keyword, or a Luhn-valid 13–19-digit number |

The label is kept ("cédula [ID_REDACTED]") so the model still understands the request. Numbers glued to other tokens and
numbers without a keyword are left alone, so legal context survives: "Ley 1755 de 2015", "artículo 17", tracking codes
such as `PQR-2026-00001`, amounts and dates (covered by `internal/privacy/privacy_test.go`). The model never needs the
real values: the petitioner's name is the `[[REMITENTE]]` placeholder, filled in from the encrypted case fields only by
`pqr-close-notifier` when the email is sent, so no reversible mapping of masked values is kept.

**Known limit:** scanned PDFs with no text layer are read by Bedrock OCR as a document (image). An image cannot be masked
before that call; the same no-training/no-retention terms apply, and the extracted text is masked for every later step.

**Logs.** Handlers log operational metadata only: `tenant_id`, `case_id`, `upload_id`, radicado, status,
HTTP method/path/status and `duration_ms`. Request bodies, query strings (which can carry a lookup PIN or a follow-up
token), headers, extracted document text and decrypted fields are never logged. As a safety net every Lambda routes
the standard logger through `privacy.RedactingWriter`: emails are masked (`n***7@h******.com`) and phones, IDs and
account numbers are replaced, even inside error messages from AWS services. Email delivery errors shown in the console
are masked the same way.

**Encryption in transit.** All endpoints are HTTPS-only Lambda Function URLs (TLS 1.2+). The S3 bucket denies requests
without TLS and requests below TLS 1.2. AWS SDK calls (DynamoDB, KMS, Bedrock, SES, S3) use TLS. Email from SES to
the recipient's mail server uses TLS when the receiving server supports it (opportunistic; a SES configuration set
with `TlsPolicy: REQUIRE` can make it mandatory).

**Encryption at rest.**

- Petitioner names, emails and optional E.164 phones, specialist emails, user names and emails, and tenant integration URLs: AES-256-GCM
  envelope encryption with per-value AWS KMS data keys (customer-managed keys, yearly rotation), bound to tenant and
  field (`kms:EncryptionContext:pqr:aad`). Only `pqr-close-notifier` may decrypt case PII (`pqr.remitterName`, `pqr.remitterEmail`, `pqr.remitterPhone`, `area.specialistEmail`); console read views always return masked values (`+57 3** *** **67`).
- **Audited break-glass contact reveal:** PII stays masked across all views by default. `POST /v1/console/cases/{id}/reveal-contact` is restricted to `ADMIN` or the `SPECIALIST` assigned to the case's department, requires a recorded notification bounce/failure (or an `ADMIN` with a mandatory `reason`), delegates decryption to `pqr-close-notifier`, appends an immutable `CONTACT_REVEALED` record to `SecurityAuditLog` (masked actor, source IP, `caseId`, sanitized `reason`), returns `Cache-Control: no-store`, and renders in volatile UI memory only (never `localStorage` or `sessionStorage`). Live SNS/Pinpoint SMS sends remain disabled (`SMS_FALLBACK_READY` is informational only).
- DynamoDB tables: encrypted at rest by DynamoDB (AES-256, AWS-managed keys).
- S3: SSE-S3 (AES-256) required on every write by bucket policy; Block Public Access on; browsers only receive 60-second
  presigned uploads.
- API keys are stored only as HMAC-SHA3-512 digests; passwords are held by Amazon Cognito.

**Delivery feedback holds no addresses.** SES bounce and complaint events (they quote the recipient) reach only
`pqr-close-notifier`, which stores the masked address and the remote server's reason with addresses redacted, never
the raw event, and tags messages with identifiers only (`tenant_id`, `case_id`, `kind`).

**Analytics read no personal data.** The KPI engine reads cases through the `byTenantKpi` index, which projects only
status, legal type, area, dates, counters and the anonymity flag; names, emails, subjects and bodies are never read to
compute a dashboard. `pii_redaction_events` stores a count of the identifiers masked before the AI, never the values.

### 3. Retention

| Data | Kept for | Mechanism |
|---|---|---|
| Raw uploads in the document inbox | Deleted after classification; at most 1 day | S3 lifecycle (tag `pqr-inbox=1`) |
| Raw attachments (uploaded PDFs, webhook files) | 30 days after upload | S3 lifecycle (tag `pqr-retention=raw-30d`, required by bucket policy) |
| Lambda logs (CloudWatch Logs) | 30 days | Log group retention `ONE_MONTH` on all 7 functions |
| Cases in a terminal state (`CLOSED_CONFIRMED`, `CLOSED_EXPIRED`, `WITHDRAWN`, `REJECTED_*`, legacy `CLOSED`) | `CASE_RETENTION_DAYS` after closing (default 180) | DynamoDB TTL on `expiresAt`; DynamoDB deletes expired items, usually within a few days |
| Open cases | Until they close | — |
| KPI snapshot (`KPI#<tenant>`: counts and rates only, no case ids, names or text) | Rebuilt every 5 minutes while viewed; dropped 7 days after the last rebuild | DynamoDB TTL on `expiresAt`; deleted with the account |
| Whole workspace | Until the tenant deletes the account | Account deletion purges cases, files, users and keys; the billing ledger and audit log are kept anonymized |

Set `CASE_RETENTION_DAYS` as a GitHub Actions variable (0 keeps closed cases). The console shows the deletion date on
each closed case.

**Not yet covered:** MCP trace records (`McpTraceLog`) and archived audit reports (`tenants/*/audit/*.json`) do not
expire with their case; objects uploaded before the 30-day tag existed are untagged and are not removed by the rule.
**Check legal retention duties before shortening retention:** archive and commercial rules (for example Ley 594 de 2000
for public entities and article 60 of the Código de Comercio, which keeps a merchant's correspondence for 10 years) may
require tenants to keep PQR files longer than 180 days. Tenants that need this must export the records before they
expire or ask for a longer `CASE_RETENTION_DAYS`.

### 4. Role under Law 1581 of 2012

Each client company (tenant) is the **Data Controller** (*Responsable del Tratamiento*) of its petitioners' data. The
service acts as **Data Processor** (*Encargado del Tratamiento*): it processes the data only to receive, classify, route,
answer and archive PQRs on the tenant's instructions, and supports the duties of article 18:

- Security and confidentiality: encryption, masking, role-based access (specialists see only their department's cases),
  and an append-only audit log.
- Purpose limitation and minimization: identifiers are masked before AI processing; logs hold metadata only; retention
  limits above.
- Petitioners' rights (access, update, deletion): tenants handle requests through the console; account deletion purges
  the workspace.
- Anonymous petitions (Ley 1755 de 2015, art. 16 núm. 2, as conditioned by ruling C-951 de 2014) are accepted without any identity; they are followed with a tracking
  number and PIN.

Data is hosted in AWS us-east-1 (United States), which is an international transmission of personal data. Tenants
should sign a data transmission contract (Decreto 1074 de 2015, compiling Decreto 1377 de 2013, art. 25) with the
operator, and confirm with counsel that the destination meets the adequacy rules of the Superintendencia de Industria y
Comercio (SIC external circular 005 of 2017 lists the United States among adequate countries, as far as we know).

---

## Español

Este documento describe cómo `pqr-mpc-audit` protege los datos personales de las PQR que procesa, cuánto tiempo se
conserva cada tipo de dato y el papel del servicio frente a la Ley 1581 de 2012. Describe lo que hacen el código y la
infraestructura de este repositorio. Las afirmaciones legales son un resumen técnico, no asesoría jurídica: haga que un
abogado las confirme para sus contratos.

### 1. Amazon Bedrock: sin entrenamiento y sin retención

La clasificación, la redacción de respuestas y la revisión de objeciones usan Amazon Bedrock (`amazon.nova-lite-v1:0`)
en la cuenta de AWS del servicio (us-east-1), detrás de un Guardrail de Bedrock.

- Según los Términos de Servicio de AWS para Amazon Bedrock (Sección 50 al momento de escribir esto; AWS renumera los
  términos, verifique el texto vigente) y la documentación de protección de datos de Bedrock, AWS **no** usa los
  prompts ni las respuestas para entrenar modelos propios ni de terceros, no los comparte con los proveedores de modelos
  y no los almacena ni registra al atender la solicitud.
- El **registro de invocaciones de modelos** de Bedrock está apagado por defecto y esta infraestructura nunca lo activa.
  Manténgalo apagado: si se activa en la cuenta, los prompts se escriben en el destino de registro elegido.
- Todo lo que lee el modelo pasa antes por el enmascaramiento de datos personales (sección 2), se marca como dato no
  confiable y lo filtra el guardrail.

### 2. Minimización de datos y cifrado

**Enmascaramiento antes de Bedrock (`backend-go/internal/privacy`).** `SanitizePII` se aplica a todo texto no confiable
antes de que llegue al modelo (punto único `guarded()` en `internal/ai/bedrock.go`): el texto de la PQR, las objeciones,
la respuesta objetada y los resultados de herramientas MCP. Patrones precompilados reemplazan:

| Dato | Marcador | Cómo se reconoce |
|---|---|---|
| Correos electrónicos | `[EMAIL_REDACTED]` | sintaxis de correo |
| Teléfonos colombianos e internacionales E.164 (celular 3xx, fijo 60x, `+57`, `+[1-9]...`, números de 7 dígitos con etiqueta) | `[PHONE_REDACTED]` | forma, prefijo E.164 o etiqueta "tel/cel/WhatsApp" |
| Documentos de identidad (cédula, NIT, T.I., C.E., pasaporte) | `[ID_REDACTED]` | palabra clave, o la forma de NIT `900.123.456-7` |
| Cuentas bancarias y tarjetas | `[ACCOUNT_REDACTED]` | palabra clave de cuenta/tarjeta, o número de 13–19 dígitos válido por Luhn |

Se conserva la etiqueta ("cédula [ID_REDACTED]") para que el modelo entienda la solicitud. Los números unidos a otros
tokens y los números sin palabra clave no se tocan, así que el contexto legal se mantiene: "Ley 1755 de 2015",
"artículo 17", radicados como `PQR-2026-00001`, montos y fechas (cubierto por `internal/privacy/privacy_test.go`). El
modelo nunca necesita los valores reales: el nombre del peticionario es el marcador `[[REMITENTE]]`, que solo
`pqr-close-notifier` reemplaza con los campos cifrados del caso al enviar el correo; por eso no se guarda ningún mapa
reversible de valores enmascarados.

**Límite conocido:** los PDF escaneados sin capa de texto los lee el OCR de Bedrock como documento (imagen). Una imagen
no se puede enmascarar antes de esa llamada; aplican los mismos términos de no entrenamiento y no retención, y el texto
extraído se enmascara en todos los pasos siguientes.

**Registros (logs).** Los manejadores solo registran metadatos operativos: `tenant_id`, `case_id`, `upload_id`, radicado,
estado, método/ruta/código HTTP y `duration_ms`. Nunca se registran cuerpos de solicitud, parámetros de
consulta (pueden llevar un PIN o un token de seguimiento), encabezados, texto extraído de documentos ni campos
descifrados. Como red de seguridad, cada Lambda envía el logger estándar a `privacy.RedactingWriter`: los correos se
enmascaran (`n***7@h******.com`) y los teléfonos, documentos y cuentas se reemplazan, incluso dentro de mensajes de
error de servicios de AWS. Los errores de entrega de correo que muestra la consola se enmascaran igual.

**Cifrado en tránsito.** Todos los puntos de acceso son Function URLs de Lambda solo HTTPS (TLS 1.2+). El bucket de S3
rechaza solicitudes sin TLS y con versiones anteriores a TLS 1.2. Las llamadas del SDK de AWS (DynamoDB, KMS, Bedrock,
SES, S3) usan TLS. El correo de SES al servidor del destinatario usa TLS cuando ese servidor lo admite (oportunista; un
configuration set de SES con `TlsPolicy: REQUIRE` lo vuelve obligatorio).

**Cifrado en reposo.**

- Nombres, correos y teléfonos opcionales (formato E.164) de peticionarios, correos de especialistas, nombres y correos de usuarios y URLs de integración:
  cifrado de sobre AES-256-GCM con claves de datos de AWS KMS por valor (claves administradas por el cliente, rotación
  anual), ligado a empresa y campo (`kms:EncryptionContext:pqr:aad`). Solo `pqr-close-notifier` puede descifrar datos personales de casos; las vistas de lectura devuelven siempre valores enmascarados (`+57 3** *** **67`).
- **Revelación excepcional auditada (*break-glass*):** los datos de contacto permanecen enmascarados por defecto en todas las vistas. `POST /v1/console/cases/{id}/reveal-contact` solo está permitido para `ADMIN` o el `SPECIALIST` del área asignada cuando al menos una notificación del caso falló o rebotó (o para `ADMIN` con `reason` obligatorio), delega el descifrado a `pqr-close-notifier`, registra un evento inmutable `CONTACT_REVEALED` en `SecurityAuditLog` (actor enmascarado, IP de origen, `caseId` y motivo saneado), responde con `Cache-Control: no-store` y se mantiene únicamente en memoria volátil en el navegador. El envío de SMS en vivo por SNS/Pinpoint permanece desactivado (`SMS_FALLBACK_READY` es solo informativo).
- Tablas de DynamoDB: cifradas en reposo por DynamoDB (AES-256, claves administradas por AWS).
- S3: SSE-S3 (AES-256) obligatorio en cada escritura por política del bucket; Block Public Access activo; los
  navegadores solo reciben cargas prefirmadas de 60 segundos.
- Las API keys se guardan solo como resúmenes HMAC-SHA3-512; las contraseñas las administra Amazon Cognito.

**La retroalimentación de entrega no guarda direcciones.** Los eventos de rebote y queja de SES (citan al
destinatario) llegan solo a `pqr-close-notifier`, que guarda la dirección enmascarada y el motivo del servidor remoto
con las direcciones redactadas, nunca el evento crudo, y etiqueta los mensajes solo con identificadores
(`tenant_id`, `case_id`, `kind`).

**La analítica no lee datos personales.** El motor de KPIs lee los casos por el índice `byTenantKpi`, que solo proyecta
estado, tipo legal, área, fechas, contadores y la marca de anonimato; nombres, correos, asuntos y cuerpos nunca se leen
para calcular un tablero. `pii_redaction_events` guarda un conteo de los identificadores enmascarados antes de la IA,
nunca sus valores.

### 3. Conservación

| Dato | Se conserva | Mecanismo |
|---|---|---|
| Cargas crudas en la bandeja de documentos | Se borran tras la clasificación; máximo 1 día | Ciclo de vida de S3 (etiqueta `pqr-inbox=1`) |
| Adjuntos crudos (PDF cargados, archivos del webhook) | 30 días desde la carga | Ciclo de vida de S3 (etiqueta `pqr-retention=raw-30d`, exigida por la política del bucket) |
| Logs de Lambda (CloudWatch Logs) | 30 días | Retención `ONE_MONTH` en los 7 grupos de logs |
| Casos en estado final (`CLOSED_CONFIRMED`, `CLOSED_EXPIRED`, `WITHDRAWN`, `REJECTED_*`, `CLOSED` heredado) | `CASE_RETENTION_DAYS` tras el cierre (por defecto 180) | TTL de DynamoDB sobre `expiresAt`; DynamoDB borra los ítems vencidos, normalmente en pocos días |
| Casos abiertos | Hasta su cierre | — |
| Instantánea de KPIs (`KPI#<empresa>`: solo conteos y tasas, sin ids, nombres ni texto de casos) | Se recalcula cada 5 minutos mientras se consulta; se borra 7 días después del último cálculo | TTL de DynamoDB sobre `expiresAt`; se elimina con la cuenta |
| Espacio de trabajo completo | Hasta que la empresa elimine la cuenta | La eliminación borra casos, archivos, usuarios y llaves; el libro de facturación y la bitácora de auditoría se conservan anonimizados |

Configure `CASE_RETENTION_DAYS` como variable de GitHub Actions (0 conserva los casos cerrados). La consola muestra la
fecha de borrado en cada caso cerrado.

**Aún no cubierto:** los registros de trazas MCP (`McpTraceLog`) y los reportes de auditoría archivados
(`tenants/*/audit/*.json`) no vencen con su caso; los objetos cargados antes de existir la etiqueta de 30 días no la
tienen y la regla no los borra. **Revise los deberes legales de conservación antes de acortar plazos:** las normas de
archivo y comerciales (por ejemplo la Ley 594 de 2000 para entidades públicas y el artículo 60 del Código de Comercio,
que exige conservar la correspondencia del comerciante 10 años) pueden obligar a las empresas a guardar los expedientes
de PQR por más de 180 días. Quien lo necesite debe exportar los registros antes de su vencimiento o pedir un
`CASE_RETENTION_DAYS` mayor.

### 4. Papel frente a la Ley 1581 de 2012

Cada empresa cliente es **Responsable del Tratamiento** de los datos de sus peticionarios. El servicio actúa como
**Encargado del Tratamiento**: trata los datos solo para recibir, clasificar, enrutar, responder y archivar PQR por
instrucción de la empresa, y apoya los deberes del artículo 18:

- Seguridad y confidencialidad: cifrado, enmascaramiento, control de acceso por roles (los especialistas solo ven los
  casos de su departamento) y una bitácora de auditoría de solo adición.
- Finalidad y minimización: los identificadores se enmascaran antes del procesamiento con IA; los logs solo guardan
  metadatos; plazos de conservación descritos arriba.
- Derechos de los titulares (conocer, actualizar, suprimir): las empresas atienden las solicitudes desde la consola; la
  eliminación de la cuenta borra el espacio de trabajo.
- Las peticiones anónimas (Ley 1755 de 2015, art. 16 núm. 2, condicionado por la Sentencia C-951 de 2014) se reciben sin identidad alguna y se consultan con radicado y PIN.

Los datos se alojan en AWS us-east-1 (Estados Unidos), lo que constituye una transmisión internacional de datos
personales. Las empresas deben suscribir un contrato de transmisión de datos (Decreto 1074 de 2015, que compila el
Decreto 1377 de 2013, art. 25) con el operador y confirmar con su abogado que el destino cumple las reglas de nivel
adecuado de protección de la Superintendencia de Industria y Comercio (hasta donde sabemos, la Circular Externa 005 de
2017 de la SIC incluye a Estados Unidos entre los países con nivel adecuado).
