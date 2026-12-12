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
  contactLabel: string;
  privacy: LegalDoc & { habeasCta: string; habeasEmail: string };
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
  contactLabel: "Contacto legal y privacidad:",
  privacy: {
    title: "Política de Tratamiento de Datos Personales y Privacidad",
    updated: "Última actualización: diciembre de 2026",
    summary:
      "Esta política describe cómo PQR Audit S.A.S. trata datos personales en cumplimiento de la Ley Estatutaria 1581 de 2012, el Decreto Único Reglamentario 1074 de 2015 y las instrucciones de la Superintendencia de Industria y Comercio (SIC) de Colombia.",
    habeasCta: "Enviar solicitud de Habeas Data / Supresión",
    habeasEmail: "privacidad@pqraudit.co",
    sections: [
      {
        heading: "1. Identificación y roles bajo la Ley 1581 de 2012",
        paragraphs: [
          "PQR Audit S.A.S. (NIT 901.000.000-1, domicilio en Bogotá D.C., Colombia, correo privacidad@pqraudit.co) opera una plataforma empresarial (B2B) de gestión y auditoría de PQR.",
          "Frente a los datos personales contenidos en las peticiones, quejas, reclamos y recursos radicados por ciudadanos o usuarios finales, la organización cliente que contrata el espacio de trabajo actúa como Responsable del Tratamiento, y PQR Audit S.A.S. actúa exclusivamente como Encargado del Tratamiento (art. 3 de la Ley 1581 de 2012). Frente a los datos corporativos de administradores, especialistas y facturación del cliente empresarial, PQR Audit S.A.S. actúa como Responsable.",
        ],
      },
      {
        heading: "2. Datos tratados y finalidades",
        paragraphs: [
          "Tratamos únicamente los datos estrictamente necesarios para prestar y asegurar el servicio:",
        ],
        bullets: [
          "Cuentas empresariales: razón social, NIT, nombre corporativo, correo laboral, rol asignado y registros de autenticación y auditoría.",
          "Trámite de PQR por cuenta del Responsable: asunto, contenido de la solicitud, archivos adjuntos permitidos, referencia de cliente y, cuando la radicación no es anónima (art. 16 núm. 2 Ley 1755 de 2015, Sentencia C-951 de 2014), nombre y correo del peticionario para entregar acuses y respuestas oficiales.",
          "Seguridad y facturación: huellas criptográficas irreversibles (HMAC-SHA3-512) para indexación, control antifraude de pruebas gratuitas y libro contable de consumo de créditos.",
        ],
      },
      {
        heading: "3. Cifrado, minimización previa a IA y transmisión internacional",
        paragraphs: [
          "Los nombres y correos de peticionarios, buzones de áreas, usuarios del portal y URLs de integración MCP se cifran en reposo mediante AES-256-GCM con claves gestionadas en AWS KMS vinculadas criptográficamente al identificador de cada empresa (tenantId). Las pantallas del portal solo exponen vistas enmascaradas.",
          "Antes de invocar modelos de lenguaje en Amazon Bedrock para clasificación o redacción de borradores, el texto pasa por un filtro determinístico (SanitizePII) que sustituye correos, teléfonos, cédulas/NIT y números de cuenta o tarjeta por marcadores neutros, y el nombre del remitente se maneja con el marcador [[REMITENTE]] hasta el despacho final del correo. Los datos enviados a Amazon Bedrock no se utilizan para entrenar modelos ni son retenidos por el proveedor del modelo.",
          "La infraestructura opera en AWS región us-east-1 (Estados Unidos) bajo estándares de transmisión internacional de datos a encargado conforme al artículo 2.2.2.25.5.1 del Decreto 1074 de 2015 y la Circular Externa 005 de 2017 de la SIC.",
        ],
      },
      {
        heading: "4. Plazos de retención y supresión automática",
        paragraphs: [
          "Aplicamos límites técnicos automáticos de retención para evitar almacenamiento indefinido:",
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
          "PQR Audit es una plataforma corporativa B2B y no está dirigida a menores de 18 años ni permite que menores creen cuentas de espacio de trabajo.",
          "Conforme al artículo 7 de la Ley 1581 de 2012 y el artículo 2.2.2.25.2.9 del Decreto 1074 de 2015, cuando una solicitud radicada ante una entidad cliente involucre datos de niños, niñas o adolescentes en ejercicio del derecho fundamental de petición, la entidad Responsable debe contar con la autorización del padre, madre o representante legal cuando la ley lo exija, y el tratamiento se limitará estrictamente a responder y proteger el interés superior y los derechos prevalentes del menor.",
        ],
      },
      {
        id: "habeas-data",
        heading: "6. Derechos de Habeas Data y solicitud de supresión de datos",
        paragraphs: [
          "Como titular de datos personales tiene derecho a conocer, actualizar, rectificar y solicitar la supresión de sus datos o revocar la autorización otorgada cuando no exista un deber legal o contractual de conservarlos (art. 8 de la Ley 1581 de 2012).",
          "Si usted radicó una PQR ante una empresa usuaria de PQR Audit, debe presentar su solicitud de Habeas Data directamente ante dicha empresa como Responsable del Tratamiento; PQR Audit ejecutará de inmediato las instrucciones del Responsable. Si es administrador de un espacio de trabajo, puede eliminar permanentemente toda la cuenta y depurar usuarios, casos, trazas y archivos desde Configuración → Zona de peligro.",
          "Para ejercer sus derechos frente a datos de los cuales PQR Audit S.A.S. es Responsable, o para reportar solicitudes de supresión, escriba a privacidad@pqraudit.co indicando nombre completo, documento o NIT, correo asociado y descripción precisa de la solicitud. Atendemos consultas en un máximo de diez (10) días hábiles (art. 14 Ley 1581) y reclamos o solicitudes de supresión en un máximo de quince (15) días hábiles (art. 15 Ley 1581).",
        ],
      },
    ],
  },
  terms: {
    title: "Términos y Condiciones del Servicio",
    updated: "Última actualización: diciembre de 2026",
    summary:
      "Estos términos regulan el acceso y uso de la plataforma empresarial PQR Audit por parte de organizaciones clientes y sus usuarios autorizados.",
    sections: [
      {
        heading: "1. Objeto del servicio y revisión humana obligatoria",
        paragraphs: [
          "PQR Audit provee herramientas de software para recibir, clasificar, calcular términos en días hábiles colombianos (Ley 1755 de 2015), consultar sistemas internos vía Model Context Protocol (MCP) y generar borradores asistidos por inteligencia artificial.",
          "PQR Audit no presta asesoría jurídica ni reemplaza el criterio profesional del cliente. Ningún borrador generado por IA se envía de forma autónoma: toda respuesta oficial o complementaria requiere revisión y aprobación expresa de un usuario humano autorizado de la organización cliente.",
        ],
      },
      {
        heading: "2. Responsabilidades de la organización cliente",
        paragraphs: [
          "Al crear un espacio de trabajo, el cliente declara que actúa en representación legítima de la empresa identificada con el NIT registrado y se compromete a:",
        ],
        bullets: [
          "Contar con base legal y aviso de privacidad propio frente a los ciudadanos o clientes cuyas PQR remite a la plataforma.",
          "Custodiar sus API Keys, credenciales de acceso y secretos de webhook, revocando de inmediato cualquier clave comprometida en Configuración → Seguridad / API Keys.",
          "Revisar la exactitud fáctica y jurídica de cada respuesta antes de aprobar su despacho.",
        ],
      },
      {
        heading: "3. Uso aceptable y seguridad",
        paragraphs: [
          "Está prohibido utilizar el servicio para enviar correo masivo no solicitado (spam), alojar código malicioso fuera de las pruebas controladas de la Consola de pruebas, vulnerar controles de aislamiento entre clientes (multi-tenant) o procesar actividades ilícitas. Los archivos con macros activas, ejecutables camuflados, entidades XXE o JavaScript embebido en PDF son bloqueados automáticamente.",
        ],
      },
      {
        heading: "4. Disponibilidad, cancelación y cierre de cuenta",
        paragraphs: [
          "El administrador puede cancelar el servicio en cualquier momento desde Configuración → Zona de peligro, sin penalidades ni plazos forzosos: las API Keys se revocan al instante y el historial permanece accesible en modo de solo lectura para soporte regulatorio. El administrador también puede ejecutar la eliminación definitiva de la cuenta y sus datos operativos.",
        ],
      },
      {
        heading: "5. Propiedad intelectual y limitación de responsabilidad",
        paragraphs: [
          "La organización cliente conserva la titularidad sobre sus datos, expedientes y respuestas. PQR Audit S.A.S. conserva la titularidad sobre el software, arquitectura y documentación de la plataforma.",
          "En la máxima medida permitida por la legislación colombiana, la responsabilidad total acumulada de PQR Audit S.A.S. derivada del servicio no excederá el valor efectivamente pagado por el cliente durante los doce (12) meses anteriores al hecho que dio origen a la reclamación.",
        ],
      },
      {
        heading: "6. Ley aplicable y jurisdicción",
        paragraphs: [
          "Estos términos se rigen por las leyes de la República de Colombia. Cualquier controversia que no se resuelva de forma directa se someterá a los jueces competentes de Bogotá D.C., Colombia.",
        ],
      },
    ],
  },
  refunds: {
    title: "Política de Facturación y Reembolsos",
    updated: "Última actualización: diciembre de 2026",
    summary:
      "Precios transparentes de pago por consumo en paquetes prepagados de créditos PQR, sin suscripciones ocultas, cargos por usuario ni renovaciones automáticas forzosas.",
    sections: [
      {
        heading: "1. Modelo de créditos prepagados y prueba gratuita",
        paragraphs: [
          "Cada espacio de trabajo elegible recibe por única vez cinco (5) créditos gratuitos de prueba por NIT y correo corporativo, sin exigir tarjeta de crédito.",
          "Una vez agotados los créditos de prueba, la empresa puede adquirir paquetes prepagados en dólares estadounidenses (USD): Starter (50 créditos por $25 USD), Growth (200 créditos por $80 USD) o Scale (1.000 créditos por $300 USD). Un (1) crédito equivale a una (1) PQR aceptada. Los créditos adquiridos no tienen fecha de vencimiento mientras la cuenta permanezca activa y no existen cobros adicionales por número de usuarios o áreas.",
        ],
      },
      {
        heading: "2. Reglas transparentes de consumo de créditos",
        paragraphs: [
          "Todo movimiento queda registrado en el libro contable inmutable disponible en la sección Facturación:",
        ],
        bullets: [
          "Archivos vacíos, ilegibles o menores al mínimo de texto extraíble: se descartan de inmediato y NO consumen créditos.",
          "Solicitudes válidas de PQR: consumen 1 crédito en el momento de su radicación (incluye clasificación, investigación MCP, segunda revisión si hay objeción y notificaciones por correo).",
          "Protección antispam y seguridad: envíos que ingresan al flujo con contenido ajeno a una PQR (spam/publicidad) o bloqueados por el guardrail de seguridad quedan registrados como crédito retenido (CREDIT_RETAINED) para cubrir los costos de inspección y evitar abuso automatizado.",
        ],
      },
      {
        heading: "3. Derecho de retracto y reembolsos sobre paquetes no utilizados",
        paragraphs: [
          "Si adquirió un paquete prepagado de créditos y aún no ha consumido ninguno de los créditos del paquete, puede solicitar el reembolso del 100 % dentro de los catorce (14) días calendario siguientes a la compra. Cuando resulte aplicable el Estatuto del Consumidor colombiano (art. 47 de la Ley 1480 de 2011), se garantiza igualmente el derecho de retracto dentro de los cinco (5) días hábiles siguientes al pago.",
          "Si se presentó un cobro duplicado o un error técnico imputable a la plataforma que descontó créditos indebidamente, PQR Audit reintegrará los créditos afectados o reembolsará el importe proporcional tras verificar la referencia en el libro contable.",
        ],
      },
      {
        heading: "4. Entornos en modo simulación y cómo solicitar un reembolso",
        paragraphs: [
          "Cuando la pasarela muestra el aviso de modo simulación (TOPUP_SIMULATED), no se captura información real de tarjetas ni se efectúa ningún cargo monetario.",
          "Para consultas de facturación o solicitudes de reembolso sobre pagos reales, escriba a facturacion@pqraudit.co indicando el NIT de la empresa y el código de referencia del movimiento en el libro contable. Respondemos en un plazo máximo de cinco (5) días hábiles y los reembolsos aprobados se procesan al mismo medio de pago original.",
        ],
      },
    ],
  },
  cookies: {
    title: "Política de Cookies y Almacenamiento Local",
    updated: "Última actualización: diciembre de 2026",
    summary:
      "PQR Audit no utiliza cookies publicitarias, píxeles de seguimiento entre sitios ni analítica invasiva de terceros. Solo empleamos almacenamiento técnico estrictamente necesario en su navegador.",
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
  contactLabel: "Legal & privacy contact:",
  privacy: {
    title: "Privacy & Personal Data Processing Policy",
    updated: "Last updated: December 2026",
    summary:
      "This policy explains how PQR Audit S.A.S. processes personal data in compliance with Colombian Statutory Law 1581 of 2012, Regulatory Decree 1074 of 2015, and guidance issued by the Superintendence of Industry and Commerce (SIC).",
    habeasCta: "Submit Habeas Data / Deletion Request",
    habeasEmail: "privacidad@pqraudit.co",
    sections: [
      {
        heading: "1. Controller and Processor roles under Law 1581 of 2012",
        paragraphs: [
          "PQR Audit S.A.S. (NIT 901.000.000-1, domiciled in Bogotá D.C., Colombia, email privacidad@pqraudit.co) operates a B2B PQR workflow and compliance platform.",
          "For personal data contained in petitions, complaints, claims, and appeals filed by citizens or end customers, the subscribing client organization acts as the Data Controller (Responsable del Tratamiento), and PQR Audit S.A.S. acts strictly as the Data Processor (Encargado del Tratamiento). For corporate account, team, and billing records of subscribing business customers, PQR Audit S.A.S. acts as Data Controller.",
        ],
      },
      {
        heading: "2. Data processed and purposes",
        paragraphs: [
          "We process only the minimum data necessary to deliver and secure the service:",
        ],
        bullets: [
          "Workspace accounts: company name, NIT/tax ID, corporate user name, work email, assigned role, and authentication/audit logs.",
          "PQR case handling on behalf of the Controller: subject, request body, permitted attachments, customer reference, and—when the filing is not anonymous (Art. 16(2), Law 1755 of 2015, ruling C-951 of 2014)—petitioner name and email solely to deliver official receipts and responses.",
          "Security and billing: irreversible cryptographic fingerprints (HMAC-SHA3-512) for indexing, single-trial enforcement, and the credit consumption ledger.",
        ],
      },
      {
        heading: "3. Encryption, pre-AI PII redaction, and international transmission",
        paragraphs: [
          "Petitioner names and emails, department alert inboxes, portal user identities, and MCP endpoint URLs are encrypted at rest with AES-256-GCM using AWS KMS envelope keys cryptographically bound to each tenantId. Portal views return masked representations only.",
          "Before calling Amazon Bedrock language models for classification or response drafting, text passes through a deterministic redactor (SanitizePII) that replaces emails, phone numbers, national IDs/NITs, and bank/card numbers with neutral placeholders, and petitioner names use the [[REMITENTE]] token until final email dispatch. Data sent to Amazon Bedrock is not used to train models and is not retained by the model provider.",
          "Infrastructure runs in AWS us-east-1 (United States) under international processor transmission standards pursuant to Decree 1074 of 2015 (Art. 2.2.2.25.5.1) and SIC External Circular 005 of 2017.",
        ],
      },
      {
        heading: "4. Automated retention and deletion schedule",
        paragraphs: [
          "We enforce automated technical retention limits so personal data is not kept indefinitely:",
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
          "PQR Audit is a B2B corporate service not directed at individuals under 18, and minors may not register workspace accounts.",
          "In accordance with Article 7 of Law 1581 of 2012 and Article 2.2.2.25.2.9 of Decree 1074 of 2015, whenever a PQR submitted to a client organization involves personal data of children or adolescents under the constitutional right of petition, the Controller organization is responsible for obtaining parent or legal-guardian authorization where required by law, and processing is strictly limited to resolving the petition while safeguarding the minor's prevailing fundamental rights.",
        ],
      },
      {
        id: "habeas-data",
        heading: "6. Habeas Data rights and data deletion requests",
        paragraphs: [
          "Data subjects have the right to access, update, rectify, and request deletion (supresión) of their personal data or revoke consent where no overriding statutory or contractual retention duty applies (Art. 8, Law 1581 of 2012).",
          "If you filed a PQR with an organization that uses PQR Audit, please submit your Habeas Data request directly to that organization as Data Controller; PQR Audit promptly executes Controller deletion instructions. Workspace administrators can also permanently purge their entire workspace—users, cases, traces, and files—at any time from Settings → Danger zone.",
          "To exercise Habeas Data or data deletion rights for records controlled by PQR Audit S.A.S., email privacidad@pqraudit.co with your full name, ID or company NIT, associated email address, and request details. We answer data inquiries within ten (10) business days (Art. 14, Law 1581) and deletion or rectification claims within fifteen (15) business days (Art. 15, Law 1581).",
        ],
      },
    ],
  },
  terms: {
    title: "Terms & Conditions of Service",
    updated: "Last updated: December 2026",
    summary:
      "These terms govern access to and use of the PQR Audit enterprise platform by client organizations and their authorized users.",
    sections: [
      {
        heading: "1. Service scope and mandatory human review",
        paragraphs: [
          "PQR Audit provides software workflows to ingest, classify, compute Colombian business-day deadlines (Law 1755 of 2015), query internal systems over the Model Context Protocol (MCP), and prepare AI-assisted response drafts.",
          "PQR Audit does not provide legal representation or legal advice. No AI-generated draft is ever dispatched autonomously: every official or supplemental response requires review and explicit approval by an authorized human member of the client organization.",
        ],
      },
      {
        heading: "2. Customer responsibilities",
        paragraphs: [
          "By creating a workspace, the customer represents that they are authorized to act for the business entity identified by the registered NIT/tax ID and agrees to:",
        ],
        bullets: [
          "Maintain an appropriate legal basis and privacy notice toward citizens or end users whose PQRs are forwarded to the platform.",
          "Safeguard API keys, user credentials, and webhook secrets, immediately revoking any compromised key in Settings → Security / API Keys.",
          "Verify factual and legal accuracy before approving any response for delivery.",
        ],
      },
      {
        heading: "3. Acceptable use and security",
        paragraphs: [
          "Customers may not use the service to send unsolicited bulk email, upload malware outside controlled Test Console templates, probe multi-tenant isolation boundaries, or process unlawful content. Active macros, disguised executables, XML entity declarations (XXE), and PDFs containing active JavaScript are blocked automatically.",
        ],
      },
      {
        heading: "4. Service cancellation and account deletion",
        paragraphs: [
          "Workspace administrators may cancel service at any time in Settings → Danger zone with no lock-in or penalty fees: API keys are revoked immediately while historical cases, ledger entries, and audit logs remain available read-only for compliance. Administrators may also permanently purge the workspace and all operational data.",
        ],
      },
      {
        heading: "5. Intellectual property and limitation of liability",
        paragraphs: [
          "Customers retain all rights to their cases, documents, and approved responses. PQR Audit S.A.S. retains all rights to the platform software, architecture, and documentation.",
          "To the maximum extent permitted under applicable law, PQR Audit S.A.S.'s aggregate liability arising out of the service shall not exceed the total fees actually paid by the customer during the twelve (12) months preceding the event giving rise to the claim.",
        ],
      },
      {
        heading: "6. Governing law and venue",
        paragraphs: [
          "These terms are governed by the laws of the Republic of Colombia. Any dispute not resolved amicably shall be submitted to the competent courts of Bogotá D.C., Colombia.",
        ],
      },
    ],
  },
  refunds: {
    title: "Billing & Refund Policy",
    updated: "Last updated: December 2026",
    summary:
      "Clear pay-as-you-go prepaid PQR credit pricing with zero hidden fees, no per-seat charges, and no forced recurring subscriptions.",
    sections: [
      {
        heading: "1. Prepaid credits and free trial",
        paragraphs: [
          "Each eligible organization receives a one-time grant of five (5) free trial PQR credits per company NIT and corporate email, with no credit card required.",
          "Additional capacity is purchased in prepaid USD credit packs: Starter (50 credits for $25 USD), Growth (200 credits for $80 USD), or Scale (1,000 credits for $300 USD). One (1) credit equals one (1) accepted PQR. Purchased credits do not expire while the workspace remains active, and there are no seat fees or monthly minimums.",
        ],
      },
      {
        heading: "2. Transparent credit consumption rules",
        paragraphs: [
          "Every balance change is recorded in the immutable billing ledger under Billing:",
        ],
        bullets: [
          "Empty, unreadable, or blank uploads below the minimum extractable text threshold are discarded immediately and consume ZERO credits.",
          "Valid PQR filings consume 1 credit at intake (covering classification, MCP tool calls, second-level objection review if needed, and transactional emails).",
          "Anti-spam and security protection: submissions that enter the pipeline carrying non-PQR spam or content blocked by AI security guardrails are logged as CREDIT_RETAINED to cover inspection overhead and deter automated abuse.",
        ],
      },
      {
        heading: "3. Refund eligibility and right of withdrawal",
        paragraphs: [
          "If you purchase a prepaid credit pack and have not used any credits from that pack, you may request a full 100% refund within fourteen (14) calendar days of purchase. Where Colombia's Consumer Statute (Art. 47, Law 1480 of 2011) applies, the five (5) business-day statutory right of withdrawal (derecho de retracto) is also honored.",
          "In the event of a duplicate charge or verified platform error that deducted credits improperly, PQR Audit will restore the affected credits or issue a proportional monetary refund after verifying the ledger reference.",
        ],
      },
      {
        heading: "4. Simulation mode notice and how to request a refund",
        paragraphs: [
          "When the checkout dialog displays the simulation notice (TOPUP_SIMULATED), no real payment card data is collected and no monetary charge occurs.",
          "For billing inquiries or refund requests on live purchases, email facturacion@pqraudit.co quoting your company NIT and the ledger reference code. We respond within five (5) business days and approved refunds are returned to the original payment method.",
        ],
      },
    ],
  },
  cookies: {
    title: "Cookie & Browser Storage Policy",
    updated: "Last updated: December 2026",
    summary:
      "PQR Audit uses zero advertising cookies, cross-site tracking pixels, or third-party behavioral analytics. We only store strictly necessary functional keys in your browser.",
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
