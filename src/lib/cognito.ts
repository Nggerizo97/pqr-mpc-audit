// Cognito (Amplify Auth) sign-in for AWS mode. Loaded lazily, only when
// NEXT_PUBLIC_AUTH_MODE=cognito. The user pool id and client id are public
// identifiers, not secrets.
import { Amplify } from "aws-amplify";
import { confirmResetPassword, confirmSignIn, fetchAuthSession, resetPassword, signIn, signOut } from "aws-amplify/auth";
import { cognitoUserPoolsTokenProvider } from "aws-amplify/auth/cognito";
import { sessionStorage } from "aws-amplify/utils";

let configured = false;
function configure() {
  if (configured) return;
  const userPoolId = process.env.NEXT_PUBLIC_COGNITO_USER_POOL_ID;
  const userPoolClientId = process.env.NEXT_PUBLIC_COGNITO_CLIENT_ID;
  if (!userPoolId || !userPoolClientId) throw new Error("Cognito no está configurado (NEXT_PUBLIC_COGNITO_USER_POOL_ID / NEXT_PUBLIC_COGNITO_CLIENT_ID).");
  Amplify.configure({ Auth: { Cognito: { userPoolId, userPoolClientId } } });
  // Keep Cognito tokens in sessionStorage, next to the app's own session (lib/api.ts), so both end
  // together. In localStorage they outlived the app session and signIn failed with
  // "There is already a signed in user".
  cognitoUserPoolsTokenProvider.setKeyValueStorage(sessionStorage);
  try {
    for (const k of Object.keys(window.localStorage)) {
      if (k.startsWith("CognitoIdentityServiceProvider.")) window.localStorage.removeItem(k); // left by older versions
    }
  } catch {
    // storage unavailable (private mode): nothing to clean
  }
  configured = true;
}

/** SRP sign-in. Invited users must replace their temporary password first. */
export async function cognitoSignIn(email: string, password: string, newPassword?: string): Promise<"DONE" | "NEW_PASSWORD_REQUIRED"> {
  configure();
  let res;
  try {
    res = await signIn({ username: email, password });
  } catch (e) {
    if ((e as { name?: string })?.name !== "UserAlreadyAuthenticatedException") throw e;
    // A Cognito session outlived the app session. End it and sign in again, so the
    // password just typed is always checked.
    await signOut();
    res = await signIn({ username: email, password });
  }
  if (res.nextStep.signInStep === "CONFIRM_SIGN_IN_WITH_NEW_PASSWORD_REQUIRED") {
    if (!newPassword) return "NEW_PASSWORD_REQUIRED";
    const c = await confirmSignIn({ challengeResponse: newPassword });
    if (!c.isSignedIn) throw new Error("Esta cuenta requiere una verificación adicional.");
    return "DONE";
  }
  if (!res.isSignedIn) throw new Error("Esta cuenta requiere una verificación adicional.");
  return "DONE";
}

export async function cognitoIdToken(): Promise<string | undefined> {
  configure();
  const s = await fetchAuthSession();
  return s.tokens?.idToken?.toString();
}

export async function cognitoSignOut() {
  configure();
  await signOut();
}

/** Maps Cognito's reset errors to messages a user can act on. */
function resetError(e: unknown): Error {
  const name = (e as { name?: string })?.name ?? "";
  const message = (e as { message?: string })?.message ?? String(e);
  switch (name) {
    case "CodeMismatchException":
    case "ExpiredCodeException":
      return new Error("El código es incorrecto o ya venció. Solicita uno nuevo.");
    case "LimitExceededException":
    case "TooManyRequestsException":
    case "TooManyFailedAttemptsException":
      return new Error("Demasiados intentos. Espera unos minutos e inténtalo de nuevo.");
    case "InvalidPasswordException":
      return new Error(`La contraseña no cumple con la política de seguridad: ${message}`);
    case "NotAuthorizedException":
      return new Error("Esta cuenta aún no puede restablecer su contraseña. Si fuiste invitado, inicia sesión primero con la contraseña temporal.");
    default:
      return new Error(message);
  }
}

/** Emails a reset code (Cognito sends it). Unknown emails look the same as known ones. */
export async function cognitoForgotPassword(email: string): Promise<void> {
  configure();
  try {
    await resetPassword({ username: email });
  } catch (e) {
    if ((e as { name?: string })?.name === "UserNotFoundException") return;
    throw resetError(e);
  }
}

export async function cognitoConfirmReset(email: string, code: string, newPassword: string): Promise<void> {
  configure();
  try {
    await confirmResetPassword({ username: email, confirmationCode: code, newPassword });
  } catch (e) {
    throw resetError(e);
  }
}
