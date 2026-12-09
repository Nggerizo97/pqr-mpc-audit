import { defineAuth } from "@aws-amplify/backend";

/**
 * Cognito user pool for individual employees. Users are created only by the
 * console-api (company sign-up and admin invitations); self sign-up is
 * disabled in backend.ts. Role, tenant and department live in the
 * UserAccount table (id = Cognito sub), never in client-writable attributes.
 */
export const auth = defineAuth({
  loginWith: { email: true },
});
