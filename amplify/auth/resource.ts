import { defineAuth } from "@aws-amplify/backend";
import { postConfirmation } from "./post-confirmation/resource";

/** Cognito user pool. Each confirmed user becomes a tenant (Tenant.id = Cognito sub). */
export const auth = defineAuth({
  loginWith: { email: true },
  userAttributes: {
    "custom:companyName": { dataType: "String", mutable: true, maxLen: 120 },
    "custom:nit": { dataType: "String", mutable: true, maxLen: 32 },
  },
  triggers: { postConfirmation },
});
