// Cognito (Amplify Auth) sign-in for AWS mode. Loaded lazily, only when
// NEXT_PUBLIC_AUTH_MODE=cognito. The user pool id and client id are public
// identifiers, not secrets.
import { Amplify } from "aws-amplify";
import { confirmSignIn, fetchAuthSession, signIn, signOut } from "aws-amplify/auth";

let configured = false;
function configure() {
  if (configured) return;
  const userPoolId = process.env.NEXT_PUBLIC_COGNITO_USER_POOL_ID;
  const userPoolClientId = process.env.NEXT_PUBLIC_COGNITO_CLIENT_ID;
  if (!userPoolId || !userPoolClientId) throw new Error("Cognito is not configured (NEXT_PUBLIC_COGNITO_USER_POOL_ID / NEXT_PUBLIC_COGNITO_CLIENT_ID).");
  Amplify.configure({ Auth: { Cognito: { userPoolId, userPoolClientId } } });
  configured = true;
}

/** SRP sign-in. Invited users must replace their temporary password first. */
export async function cognitoSignIn(email: string, password: string, newPassword?: string): Promise<"DONE" | "NEW_PASSWORD_REQUIRED"> {
  configure();
  const res = await signIn({ username: email, password });
  if (res.nextStep.signInStep === "CONFIRM_SIGN_IN_WITH_NEW_PASSWORD_REQUIRED") {
    if (!newPassword) return "NEW_PASSWORD_REQUIRED";
    const c = await confirmSignIn({ challengeResponse: newPassword });
    if (!c.isSignedIn) throw new Error("Additional verification is required for this account.");
    return "DONE";
  }
  if (!res.isSignedIn) throw new Error("Additional verification is required for this account.");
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
