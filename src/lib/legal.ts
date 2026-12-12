import type { Lang } from "./i18n";

export interface LegalSection {
  id?: string;
  heading: string;
  paragraphs: string[];
  bullets?: string[];
}

export interface LegalDoc {
  title: string;
  updated: string;
  summary: string;
  sections: LegalSection[];
}

export interface CookieRow {
  key: string;
  storage: string;
  purpose: string;
  duration: string;
}

export interface LegalBundle {
  navLabel: string;
  backHome: string;
  privacy: LegalDoc & { habeasBanner: string; habeasCta: string };
  terms: LegalDoc;
  refunds: LegalDoc;
  cookies: LegalDoc & {
    tableCols: { key: string; storage: string; purpose: string; duration: string };
    rows: CookieRow[];
  };
}

const es: LegalBundle = {
  navLabel: "Documentación legal",
  backHome: "Volver al inicio",
  privacy: {
    title: "Política de Tratamiento de Datos Personales y Privacidad",
    updated: "Última actualización: diciembre de 2026",
    summary:
      "Esta política describe cómo PQR Audit (proyecto en entorno de demostración) trata datos personales conforme a los principios de la Ley Estatutaria 1581 de 2012, el Decreto Único Reglamentario 1074 de 2015 y las directrices técnicas de protección de datos en Colombia.",
    habeasBanner: "Supresión inmediata de cuenta desde Configuración → Zona de peligro o ante la entidad donde radicó su PQR.",
    habeasCta: "Ver derechos y supresión de datos",
    sections: [
      {
        heading: "1. Naturaleza de la plataforma y roles bajo la Ley 1581 de 2012",
        paragraphs: [
          "PQR Audit (proyecto en entorno de demostración) es una plataforma técnica de software para la gestión, clasificación y auditoría de PQR.",
          "Frente a los datos personales contenidos en las peticiones, quejas, reclamos y recursos radicados por ciudadanos o usuarios finales, la organización que configura y opera el espacio de trabajo actúa como Responsable del Tratamiento, mientras que la plataforma PQR Audit opera exclusivamente como soporte técnico Encargado del Tratamiento (art. 3 de la Ley 1581 de 2012). Los datos de cuentas de usuario creadas para probar o administrar el espacio de trabajo se tratan únicamente para autenticar sesiones y registrar la bitácora de seguridad.",
        ],
      },
      {
        heading: "2. Datos tratados y finalidades",
        paragraphs: [
          "Se tratan únicamente los datos estrictamente necesarios para operar y asegurar el flujo de atención:",
        ],
        bullets: [
          "Cuentas del espacio de trabajo: nombre de la organización, identificador tributario (NIT), nombre del usuario, correo laboral, rol asignado y registros de autenticación y auditoría.",
          "Trámite de PQR por cuenta del Responsable: asunto, contenido de la solicitud, archivos adjuntos permitidos, referencia de cliente y, cuando la radicación no es anónima (art. 16 núm. 2 Ley 1755 de 2015, Sentencia C-951 de 2014), nombre y correo del peticionario para entregar acuses y respuestas oficiales.",
          "Seguridad y control de créditos: huellas criptográficas irreversibles (HMAC-SHA3-512) para indexación, control antifraude de créditos de prueba y libro contable de consumo.",
        ],
      },
      {
        heading: "3. Cifrado, minimización previa a IA y transmisión internacional",
        paragraphs: [
          "Los nombres y correos de peticionarios, buzones de áreas, usuarios del portal y URLs de integración MCP se cifran en reposo mediante AES-256-GCM con claves gestionadas en AWS KMS vinculadas criptográficamente al identificador de cada espacio de trabajo (tenantId). Las pantallas del portal solo exponen vistas enmascaradas.",
          "Antes de invocar modelos de lenguaje en Amazon Bedrock para clasificación o redacción de borradores, el texto pasa por un filtro determinístico (SanitizePII) que sustituye correos, teléfonos, cédulas/NIT y números de cuenta o tarjeta por marcadores neutros, y el nombre del remitente se maneja con el marcador [[REMITENTE]] hasta el despacho final del correo. Los datos enviados a Amazon Bedrock no se utilizan para entrenar modelos ni son retenidos por el proveedor del modelo.",
          "La infraestructura en la nube opera en AWS región us-east-1 (Estados Unidos) bajo estándares de transmisión segura a encargado conforme al artículo 2.2.2.25.5.1 del Decreto 1074 de 2015 y la Circular Externa 005 de 2017 de la SIC.",
        ],
      },
      {
        heading: "4. Plazos de retención y supresión automática",
        paragraphs: [
          "La plataforma aplica límites técnicos automáticos de retención para evitar almacenamiento indefinido:",
        ],
        bullets: [
          "Buzón temporal de carga de documentos: eliminación tras la extracción y expiración máxima de 24 horas.",
          "Adjuntos originales y registros operativos (CloudWatch): eliminación automática a los 30 días.",
          "Expedientes cerrados (conformes, vencidos, desistidos o rechazados): eliminación automática por TTL a los 180 días por defecto desde el cierre.",
        ],
      },
      {
        heading: "5. Datos de niños, niñas y adolescentes (consentimiento parental)",
        paragraphs: [
          "PQR Audit es una herramienta orientada a equipos institucionales y empresariales; no está dirigida a menores de 18 años ni permite que menores creen cuentas de espacio de trabajo.",
          "Conforme al artículo 7 de la Ley 1581 de 2012 y el artículo 2.2.2.25.2.9 del Decreto 1074 de 2015, cuando una solicitud radicada ante una organización usuaria involucre datos de niños, niñas o adolescentes en ejercicio del derecho fundamental de petición, la entidad Responsable debe contar con la autorización del padre, madre o representante legal cuando la ley lo exija, limitando el tratamiento estrictamente a responder y salvaguardar el interés superior y los derechos prevalentes del menor.",
        ],
      },
      {
        id: "habeas-data",
        heading: "6. Derechos de Habeas Data y supresión de datos",
        paragraphs: [
          "Todo titular de datos personales tiene derecho a conocer, actualizar, rectificar y solicitar la supresión de sus datos o revocar la autorización otorgada cuando no exista un deber legal o contractual de conservarlos (art. 8 de la Ley 1581 de 2012).",
          "Si usted radicó una PQR ante una organización que utiliza esta plataforma, debe presentar su consulta o solicitud de supresión directamente ante los canales oficiales de dicha organización como Responsable del Tratamiento, dentro de los términos legales de diez (10) días hábiles para consultas (art. 14 Ley 1581) y quince (15) días hábiles para reclamos o supresión (art. 15 Ley 1581).",
          "Si usted creó o administra un espacio de trabajo en PQR Audit (proyecto en entorno de demostración), puede ejecutar en cualquier momento la supresión inmediata y permanente de toda la cuenta —incluidos usuarios, casos, trazas MCP, claves y archivos almacenados— directamente desde Configuración → Zona de peligro → Eliminar cuenta y depurar datos.",
        ],
      },
    ],
  },
  terms: {
    title: "Términos y Condiciones de Uso",
    updated: "Última actualización: diciembre de 2026",
    summary:
      "Estos términos regulan el acceso y uso de PQR Audit (proyecto en entorno de demostración) por parte de organizaciones usuarias y sus integrantes autorizados.",
    sections: [
      {
        heading: "1. Objeto de la plataforma y revisión humana obligatoria",
        paragraphs: [
          "PQR Audit (proyecto en entorno de demostración) provee flujos de software para recibir, clasificar, calcular términos en días hábiles colombianos (Ley 1755 de 2015), consultar sistemas conectados vía Model Context Protocol (MCP) y preparar borradores asistidos por inteligencia artificial.",
          "La plataforma no presta asesoría jurídica ni reemplaza el criterio profesional del usuario. Ningún borrador generado por IA se envía de forma autónoma: toda respuesta oficial o complementaria requiere revisión y aprobación expresa de un usuario humano autorizado.",
        ],
      },
      {
        heading: "2. Responsabilidades del usuario del espacio de trabajo",
        paragraphs: [
          "Al registrar o utilizar un espacio de trabajo, el usuario se compromete a:",
        ],
        bullets: [
          "Contar con autorización y aviso de privacidad propio antes de ingresar datos personales reales de terceros fuera de datos sintéticos de prueba.",
          "Custodiar sus API Keys, credenciales de acceso y secretos de webhook, revocando de inmediato cualquier clave expuesta en Configuración → Seguridad / API Keys.",
          "Verificar la exactitud fáctica y jurídica de cada respuesta antes de aprobar su despacho.",
        ],
      },
      {
        heading: "3. Uso aceptable y controles de seguridad",
        paragraphs: [
          "Está prohibido utilizar la plataforma para enviar correo masivo no solicitado (spam), alojar código malicioso fuera de las plantillas controladas de la Consola de pruebas, intentar vulnerar el aislamiento entre espacios de trabajo (multi-tenant) o procesar contenidos ilícitos. Los archivos con macros activas, ejecutables camuflados, entidades XXE o JavaScript embebido en PDF son bloqueados automáticamente.",
        ],
      },
      {
        heading: "4. Cancelación y eliminación de cuenta",
        paragraphs: [
          "El administrador puede cancelar el espacio de trabajo en cualquier momento desde Configuración → Zona de peligro, sin plazos forzosos: las API Keys se revocan al instante y el historial permanece accesible en modo de solo lectura. El administrador también puede ejecutar la eliminación definitiva de la cuenta y la depuración completa de sus datos operativos.",
        ],
      },
      {
        heading: "5. Titularidad de los datos y alcance de responsabilidad",
        paragraphs: [
          "Cada organización usuaria conserva la titularidad sobre los datos, expedientes y respuestas que gestiona en su espacio de trabajo, mientras que el código, arquitectura y documentación corresponden al proyecto PQR Audit.",
          "Dado que PQR Audit opera como proyecto en entorno de demostración, el software se proporciona según disponibilidad técnica y en la máxima medida permitida por la ley aplicable la responsabilidad derivada de su uso se limita al importe efectivamente pagado, si lo hubiere, durante los doce (12) meses anteriores al evento.",
        ],
      },
      {
        heading: "6. Marco normativo de referencia",
        paragraphs: [
          "Estos términos se interpretan conforme a las leyes de la República de Colombia aplicables a los flujos de derecho de petición y protección de datos implementados en la plataforma.",
        ],
      },
    ],
  },
  refunds: {
    title: "Política de Créditos, Facturación y Reembolsos",
    updated: "Última actualización: diciembre de 2026",
    summary:
      "Reglas transparentes del sistema de créditos PQR, operación en modo simulación sin cobros reales y lineamientos de reembolso aplicables a recargas.",
    sections: [
      {
        heading: "1. Modelo de créditos y prueba inicial",
        paragraphs: [
          "Cada espacio de trabajo elegible recibe por única vez cinco (5) créditos iniciales de prueba por identificador tributario (NIT) y correo registrado, sin solicitar tarjeta de crédito.",
          "El catálogo de paquetes prepagados de referencia contempla Starter (50 créditos · $25 USD), Growth (200 créditos · $80 USD) y Scale (1.000 créditos · $300 USD), donde un (1) crédito equivale a una (1) PQR aceptada, sin cobros por usuario ni cargos recurrentes ocultos.",
        ],
      },
      {
        heading: "2. Reglas transparentes de consumo en el libro contable",
        paragraphs: [
          "Todo movimiento queda registrado en el libro contable auditable disponible en la sección Facturación:",
        ],
        bullets: [
          "Archivos vacíos, ilegibles o menores al mínimo de texto extraíble: se descartan de inmediato y NO consumen créditos.",
          "Solicitudes válidas de PQR: consumen 1 crédito en el momento de su radicación (incluye clasificación, investigación MCP, segunda revisión si hay objeción y notificaciones).",
          "Protección antispam y seguridad: envíos con contenido ajeno a una PQR (spam) o bloqueados por el guardrail de seguridad quedan registrados como crédito retenido (CREDIT_RETAINED) para cubrir la inspección y evitar abuso automatizado.",
        ],
      },
      {
        heading: "3. Operación en modo simulación (cargo $0)",
        paragraphs: [
          "En PQR Audit (proyecto en entorno de demostración), la pasarela de la sección Facturación opera exclusivamente en modo simulación (TOPUP_SIMULATED): no recopila datos reales de tarjetas bancarias ni realiza ningún cobro monetario. Las recargas simuladas sirven únicamente para verificar la validación criptográfica HMAC de webhooks y la contabilidad idempotente de créditos.",
        ],
      },
      {
        heading: "4. Lineamientos de retracto y reembolso en despliegues comerciales",
        paragraphs: [
          "En despliegues donde el operador del entorno habilite una pasarela de pagos real, los paquetes prepagados sin créditos consumidos son reembolsables al 100 % dentro de los catorce (14) días calendario posteriores a la compra, respetando además el derecho legal de retracto de cinco (5) días hábiles previsto en el artículo 47 de la Ley 1480 de 2011 (Estatuto del Consumidor) cuando resulte aplicable, así como la reposición inmediata de créditos ante errores técnicos verificables mediante la referencia del libro contable.",
        ],
      },
    ],
  },
  cookies: {
    title: "Política de Cookies y Almacenamiento Local",
    updated: "Última actualización: diciembre de 2026",
    summary:
      "PQR Audit no utiliza cookies publicitarias, píxeles de seguimiento entre sitios ni analítica invasiva de terceros. Solo emplea almacenamiento técnico estrictamente necesario en su navegador.",
    tableCols: {
      key: "Clave",
      storage: "Tipo",
      purpose: "Finalidad estrictamente funcional",
      duration: "Duración",
    },
    rows: [
      {
        key: "pqr.session.v2 / CognitoIdentityServiceProvider.*",
        storage: "sessionStorage",
        purpose: "Mantener la sesión autenticada del usuario y su rol en la pestaña activa.",
        duration: "Hasta cerrar sesión o la pestaña del navegador",
      },
      {
        key: "pqr.welcome / pqr.accountDeleted",
        storage: "sessionStorage",
        purpose: "Mostrar una única vez el aviso de bienvenida o confirmación de eliminación de cuenta.",
        duration: "Lectura única inmediata",
      },
      {
        key: "pqr.intakeConsent.v1",
        storage: "sessionStorage",
        purpose: "Recordar la confirmación de consentimiento en la Consola de pruebas durante la sesión actual.",
        duration: "Hasta cerrar la pestaña",
      },
      {
        key: "pqr.lang",
        storage: "localStorage",
        purpose: "Recordar el idioma de interfaz seleccionado por el usuario (Español o Inglés).",
        duration: "Persistente hasta que el usuario cambie el idioma o borre datos del sitio",
      },
      {
        key: "pqr.cookieNotice.v1",
        storage: "localStorage",
        purpose: "Recordar que usted cerró el aviso informativo de almacenamiento esencial.",
        duration: "Persistente hasta borrar los datos del navegador",
      },
    ],
    sections: [
      {
        heading: "1. Ausencia de rastreadores publicitarios",
        paragraphs: [
          "No cargamos redes de anuncios, rastreadores de redes sociales ni scripts de perfilamiento comercial en ninguna vista pública (/ y /consulta) ni dentro del panel autenticado.",
        ],
      },
      {
        heading: "2. Cómo gestionar o borrar este almacenamiento",
        paragraphs: [
          "Puede eliminar en cualquier momento los datos del sitio desde la configuración de privacidad de su navegador (Borrar datos de navegación → Cookies y datos de sitios). Tenga en cuenta que al borrar sessionStorage se cerrará su sesión activa en el portal.",
        ],
      },
    ],
  },
};

const en: LegalBundle = {
  navLabel: "Legal documentation",
  backHome: "Back to home",
  privacy: {
    title: "Privacy & Personal Data Processing Policy",
    updated: "Last updated: December 2026",
    summary:
      "This policy explains how PQR Audit (demonstration platform) handles personal data in alignment with Colombian Statutory Law 1581 of 2012, Regulatory Decree 1074 of 2015, and technical data-protection best practices.",
    habeasBanner: "Immediate self-service account purge in Settings → Danger zone, or via the organization where you filed your PQR.",
    habeasCta: "View Habeas Data & deletion options",
    sections: [
      {
        heading: "1. Platform scope and roles under Law 1581 of 2012",
        paragraphs: [
          "PQR Audit (demonstration platform) is a technical software platform for PQR intake, classification, and compliance auditing.",
          "For personal data contained in petitions, complaints, claims, and appeals filed by citizens or end users, the organization configuring and operating the workspace acts as Data Controller (Responsable del Tratamiento), while PQR Audit operates strictly as technical Data Processor (Encargado del Tratamiento). Workspace account credentials created to evaluate or administer the platform are processed solely to authenticate sessions and record security audit events.",
        ],
      },
      {
        heading: "2. Data processed and purposes",
        paragraphs: [
          "Only the minimum data required to run and secure the workflow is processed:",
        ],
        bullets: [
          "Workspace accounts: organization name, NIT/tax ID, user name, work email, assigned role, and authentication/audit logs.",
          "PQR case handling on behalf of the Controller: subject, request body, permitted attachments, customer reference, and—when the filing is not anonymous (Art. 16(2), Law 1755 of 2015, ruling C-951 of 2014)—petitioner name and email solely to deliver official receipts and responses.",
          "Security and credit accounting: irreversible cryptographic fingerprints (HMAC-SHA3-512) for indexing, single-trial enforcement, and the credit consumption ledger.",
        ],
      },
      {
        heading: "3. Encryption, pre-AI PII redaction, and international transmission",
        paragraphs: [
          "Petitioner names and emails, department alert inboxes, portal user identities, and MCP endpoint URLs are encrypted at rest with AES-256-GCM using AWS KMS envelope keys cryptographically bound to each workspace (tenantId). Portal views return masked representations only.",
          "Before calling Amazon Bedrock language models for classification or response drafting, text passes through a deterministic redactor (SanitizePII) that replaces emails, phone numbers, national IDs/NITs, and bank/card numbers with neutral placeholders, and petitioner names use the [[REMITENTE]] token until final email dispatch. Data sent to Amazon Bedrock is not used to train models and is not retained by the model provider.",
          "Cloud infrastructure runs in AWS us-east-1 (United States) under encrypted processor transmission controls aligned with Decree 1074 of 2015 (Art. 2.2.2.25.5.1) and SIC External Circular 005 of 2017.",
        ],
      },
      {
        heading: "4. Automated retention and deletion schedule",
        paragraphs: [
          "Automated technical retention limits ensure data is not kept indefinitely:",
        ],
        bullets: [
          "Temporary upload inbox: deleted immediately after extraction, with a hard 24-hour S3 expiry rule.",
          "Raw case attachments and operational logs (CloudWatch): automatically purged after 30 days.",
          "Terminal cases (confirmed, expired, withdrawn, or rejected): automatically deleted via DynamoDB TTL 180 days after closure by default.",
        ],
      },
      {
        heading: "5. Minors' data and parental/guardian consent",
        paragraphs: [
          "PQR Audit is designed for institutional and enterprise teams; it is not directed at individuals under 18, and minors may not register workspace accounts.",
          "In accordance with Article 7 of Law 1581 of 2012 and Article 2.2.2.25.2.9 of Decree 1074 of 2015, whenever a PQR submitted to an operating organization involves personal data of children or adolescents under the constitutional right of petition, the Controller organization is responsible for obtaining parent or legal-guardian authorization where required by law, strictly limiting processing to resolving the petition while safeguarding the minor's prevailing fundamental rights.",
        ],
      },
      {
        id: "habeas-data",
        heading: "6. Habeas Data rights and data deletion",
        paragraphs: [
          "Data subjects have the right to access, update, rectify, and request deletion (supresión) of their personal data or revoke consent where no overriding statutory or contractual retention duty applies (Art. 8, Law 1581 of 2012).",
          "If you filed a PQR with an organization using this platform, submit your inquiry or deletion request directly through that organization's official channels as Data Controller, subject to the statutory response windows of ten (10) business days for inquiries (Art. 14, Law 1581) and fifteen (15) business days for claims or deletion requests (Art. 15, Law 1581).",
          "If you created or administer a workspace on PQR Audit (demonstration platform), you can execute an immediate, permanent purge of the entire account—including all users, cases, MCP traces, API keys, and stored files—at any time from Settings → Danger zone → Delete account and purge data.",
        ],
      },
    ],
  },
  terms: {
    title: "Terms & Conditions of Use",
    updated: "Last updated: December 2026",
    summary:
      "These terms govern access to and use of PQR Audit (demonstration platform) by participating organizations and their authorized users.",
    sections: [
      {
        heading: "1. Platform scope and mandatory human review",
        paragraphs: [
          "PQR Audit (demonstration platform) provides software workflows to ingest, classify, compute Colombian business-day deadlines (Law 1755 of 2015), query connected systems over the Model Context Protocol (MCP), and prepare AI-assisted response drafts.",
          "The platform does not provide legal representation or legal advice. No AI-generated draft is ever dispatched autonomously: every official or supplemental response requires review and explicit approval by an authorized human user.",
        ],
      },
      {
        heading: "2. Workspace user responsibilities",
        paragraphs: [
          "By registering or operating a workspace, users agree to:",
        ],
        bullets: [
          "Hold valid legal authorization and provide their own privacy notice before submitting real third-party personal data outside synthetic test payloads.",
          "Safeguard API keys, user credentials, and webhook secrets, immediately revoking any exposed key in Settings → Security / API Keys.",
          "Verify factual and legal accuracy before approving any response for delivery.",
        ],
      },
      {
        heading: "3. Acceptable use and security controls",
        paragraphs: [
          "Users may not use the platform to send unsolicited bulk email, upload malware outside controlled Test Console templates, probe multi-tenant isolation boundaries, or process unlawful content. Active macros, disguised executables, XML entity declarations (XXE), and PDFs containing active JavaScript are blocked automatically.",
        ],
      },
      {
        heading: "4. Service cancellation and account purge",
        paragraphs: [
          "Workspace administrators may cancel a workspace at any time in Settings → Danger zone with no lock-in: API keys are revoked immediately while historical cases, ledger entries, and audit logs remain available read-only. Administrators may also permanently delete the account and purge all operational records.",
        ],
      },
      {
        heading: "5. Data ownership and limitation of liability",
        paragraphs: [
          "Each participating organization retains ownership over the cases, documents, and responses managed in its workspace, while the platform software, architecture, and documentation belong to the PQR Audit project.",
          "Because PQR Audit operates as a demonstration platform, the software is provided on an as-available basis and, to the maximum extent permitted by applicable law, aggregate liability arising out of its use shall not exceed the amount actually paid, if any, during the twelve (12) months preceding the event.",
        ],
      },
      {
        heading: "6. Governing legal framework",
        paragraphs: [
          "These terms are construed in accordance with the laws of the Republic of Colombia governing right-of-petition workflows and personal data protection implemented by the platform.",
        ],
      },
    ],
  },
  refunds: {
    title: "Credits, Billing & Refund Policy",
    updated: "Last updated: December 2026",
    summary:
      "Transparent PQR credit accounting rules, zero-charge payment simulation notice, and refund standards for credit packs.",
    sections: [
      {
        heading: "1. Credit model and initial trial",
        paragraphs: [
          "Each eligible workspace receives a one-time grant of five (5) free trial PQR credits per company NIT/tax ID and registered email, with no credit card required.",
          "Reference prepaid credit tiers consist of Starter (50 credits · $25 USD), Growth (200 credits · $80 USD), and Scale (1,000 credits · $300 USD), where one (1) credit equals one (1) accepted PQR, with no per-seat fees or hidden recurring subscriptions.",
        ],
      },
      {
        heading: "2. Transparent credit consumption rules",
        paragraphs: [
          "Every balance movement is recorded in the immutable billing ledger under Billing:",
        ],
        bullets: [
          "Empty, unreadable, or blank uploads below the minimum extractable text threshold are discarded immediately and consume ZERO credits.",
          "Valid PQR filings consume 1 credit at intake (covering classification, MCP tool calls, second-level objection review if needed, and notifications).",
          "Anti-spam and security protection: submissions carrying non-PQR spam or content blocked by AI security guardrails are logged as CREDIT_RETAINED to cover inspection overhead and deter automated abuse.",
        ],
      },
      {
        heading: "3. Simulation mode operation ($0 charged)",
        paragraphs: [
          "On PQR Audit (demonstration platform), checkout under Billing runs strictly in simulation mode (TOPUP_SIMULATED): no real payment card data is collected and no monetary charge is made. Simulated top-ups exist solely to demonstrate HMAC webhook verification and idempotent credit ledger accounting.",
        ],
      },
      {
        heading: "4. Withdrawal and refund standards for commercial deployments",
        paragraphs: [
          "In deployments where an operator enables a live payment gateway, unused prepaid credit packs are eligible for a full 100% refund within fourteen (14) calendar days of purchase, also honoring Colombia's five (5) business-day statutory right of withdrawal (Art. 47, Law 1480 of 2011) where applicable, as well as immediate credit restoration for verifiable platform errors referenced in the billing ledger.",
        ],
      },
    ],
  },
  cookies: {
    title: "Cookie & Browser Storage Policy",
    updated: "Last updated: December 2026",
    summary:
      "PQR Audit uses zero advertising cookies, cross-site tracking pixels, or third-party behavioral analytics. Only strictly necessary functional keys are stored in your browser.",
    tableCols: {
      key: "Key",
      storage: "Storage",
      purpose: "Strictly necessary purpose",
      duration: "Retention",
    },
    rows: [
      {
        key: "pqr.session.v2 / CognitoIdentityServiceProvider.*",
        storage: "sessionStorage",
        purpose: "Keeps your authenticated user session and role active inside the current browser tab.",
        duration: "Until sign-out or closing the browser tab",
      },
      {
        key: "pqr.welcome / pqr.accountDeleted",
        storage: "sessionStorage",
        purpose: "Displays the one-time workspace welcome or account-deletion confirmation banner.",
        duration: "Cleared immediately on first read",
      },
      {
        key: "pqr.intakeConsent.v1",
        storage: "sessionStorage",
        purpose: "Remembers privacy consent confirmation in the Test Console during the active tab session.",
        duration: "Until the tab is closed",
      },
      {
        key: "pqr.lang",
        storage: "localStorage",
        purpose: "Remembers your chosen interface language (Spanish or English).",
        duration: "Persistent until changed or site data is cleared",
      },
      {
        key: "pqr.cookieNotice.v1",
        storage: "localStorage",
        purpose: "Remembers dismissal of the essential storage notice banner.",
        duration: "Persistent until browser site data is cleared",
      },
    ],
    sections: [
      {
        heading: "1. Zero advertising or cross-site trackers",
        paragraphs: [
          "We do not load ad networks, social media tracking pixels, or third-party profiling scripts on any public page (/ and /consulta) or authenticated workspace route.",
        ],
      },
      {
        heading: "2. Managing or clearing browser storage",
        paragraphs: [
          "You can clear site storage at any time through your browser's privacy settings (Clear browsing data → Cookies and site data). Clearing sessionStorage signs you out of any open portal tab.",
        ],
      },
    ],
  },
};

export const legalDocs: Record<Lang, LegalBundle> = { es, en };
