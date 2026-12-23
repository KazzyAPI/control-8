# Signing in with company accounts

People sign in with the accounts they already have. Their groups at the provider decide what they may do in Control 8.

**The short way:** open **Setup** and do step 2. Choose the provider, follow its steps, and run one command. It asks for the client secret in the terminal, so the secret never passes through a web page.

This page is for people who put everything into the manifests before the first start, and for when something does not work.

## Settings

Register Control 8 at the provider as a web application with a client secret. Its callback address is `<C8_PUBLIC_URL>/auth/callback`.

| Setting | Where | Meaning |
|---|---|---|
| `C8_OIDC_ISSUER`, `C8_OIDC_CLIENT_ID` | ConfigMap | The provider, and Control 8 at that provider |
| `C8_OIDC_CLIENT_SECRET` | Secret | |
| `C8_OIDC_ORGANIZATION` | ConfigMap | Who may sign in. Required for Google, GitHub and GitLab.com, where anybody can have an account. Put commas between several |
| `C8_BOOTSTRAP_ADMIN_GROUP` | ConfigMap | This group becomes global admin when Control 8 starts and has none yet |
| `C8_OIDC_NAME` | ConfigMap | What the button says; by default "your company account" |
| `C8_OIDC_GROUPS_CLAIM` | ConfigMap | Where the groups are; by default `groups` |
| `C8_OIDC_SCOPES` | ConfigMap | Only when the provider needs other scopes than Control 8 picks |

One installation has one provider, because a role names a group and not where it comes from. For several providers at once, or for SAML and LDAP, put Dex, Keycloak or Authentik in between.

## Providers

| Provider | `C8_OIDC_ISSUER` | Also needed | A group looks like |
|---|---|---|---|
| [Google Workspace](#google-workspace) | `https://accounts.google.com` | `C8_OIDC_ORGANIZATION: acme.com` | `platform@acme.com` |
| [Microsoft Entra ID](#microsoft-entra-id) | `https://login.microsoftonline.com/<tenant ID>/v2.0` | a groups claim | the object ID of the group |
| [Okta](#okta) | `https://acme.okta.com` | a groups claim filter | `platform` |
| [GitHub](#github) | `https://github.com/login/oauth` | `C8_OIDC_ORGANIZATION: acme` | `acme/platform` |
| GitHub Enterprise | `https://github.acme.com/login/oauth` | `C8_OIDC_ORGANIZATION: acme` | `acme/platform` |
| [GitLab.com](#gitlab) | `https://gitlab.com` | `C8_OIDC_ORGANIZATION: acme` | `acme/platform` |
| GitLab, own server | `https://gitlab.acme.com` | | `acme/platform` |
| [Auth0](#auth0) | `https://acme.eu.auth0.com/` | an action, `C8_OIDC_GROUPS_CLAIM: https://control-8/groups` | a role, `platform` |
| [AWS Cognito](#aws-cognito) | `https://cognito-idp.<region>.amazonaws.com/<user pool ID>` | `C8_OIDC_GROUPS_CLAIM: cognito:groups` | `platform` |
| [Keycloak](#keycloak) | `https://id.acme.com/realms/acme` | a group mapper | `platform` |
| [Authentik](#authentik) | `https://id.acme.com/application/o/<slug>/` | | `platform` |
| Authelia, Dex, JumpCloud, OneLogin, Ping, Zitadel and others | the issuer they name | groups in the ID token or in the user info | `platform` |

### Google Workspace

1. In a project of your organization, set the audience to **Internal** and create a [client](https://console.cloud.google.com/auth/clients) of the type **Web application**.
2. Turn on the [Cloud Identity API](https://console.cloud.google.com/apis/library/cloudidentity.googleapis.com) in the same project. Control 8 asks it for the groups of each person when they sign in, with that person's own permission. It needs no service account.

The domain itself is a group of everybody in it, for example to let the whole company read a product. Only groups that somebody is in directly count.

### Microsoft Entra ID

1. Under **App registrations**, register an app for this directory only, with a redirect URI of the type **Web**.
2. Under **Certificates & secrets**, create a client secret and copy its **value**, not its ID. It expires; note the date.
3. Under **Token configuration**, add a groups claim for security groups.

Entra leaves the groups out for people who are in more than 200. Control 8 then asks Microsoft Graph for them, with the permission `User.Read` that every app has.

For names instead of object IDs, define app roles, assign your groups to them, and set `C8_OIDC_GROUPS_CLAIM: roles`.

### Okta

1. Create an app integration: **OIDC**, then **Web Application**. Assign everybody who may sign in.
2. Under **Sign On**, **OpenID Connect ID Token**, set the groups claim filter to `groups`, **Matches regex**, `.*`.

### GitHub

Register an OAuth app that belongs to the organization: `https://github.com/organizations/<organization>/settings/applications/new`. Members of the organization may sign in. Teams are groups, written `organization/team` in lower case; the organization itself is a group of all its members.

### GitLab

Add an application with the scopes `openid`, `profile` and `email`, and leave **Confidential** ticked: for a group under **Settings**, **Applications**, or on your own server in the **Admin area**. Groups keep their whole path.

### Auth0

1. Create an application of the type **Regular Web Application**.
2. Auth0 has roles instead of groups, and does not send them by itself. Add this action to the **post-login** flow:

```js
exports.onExecutePostLogin = async (event, api) => {
  api.idToken.setCustomClaim('https://control-8/groups', event.authorization?.roles ?? []);
};
```

The name only has to be the same in both places; it is no address that anybody opens.

### AWS Cognito

Create an app client of the type **Traditional web application**, and allow it the scopes `openid`, `email` and `profile`.

### Keycloak

1. Create an **OpenID Connect** client with **Client authentication** turned on.
2. In its dedicated client scope, add a **Group Membership** mapper with the claim name `groups`, and turn **Full group path** off.

### Authentik

Create an application with an **OAuth2/OpenID** provider of the type **Confidential**. Groups come with the scope `profile`.

## When it does not work

The sign-in page says what went wrong, and the audit log keeps it. What the provider answered is in the log of Control 8: `kubectl -n control8 logs deployment/control8 | grep 'company sign-in'`.

| `/login?error=` | What to look at |
|---|---|
| `idp_unavailable` | The issuer has to be spelled as the provider spells it, and Control 8 has to reach it. Setup shows the exact reason |
| `idp_refused` | The provider refused the person or a scope. If it does not know a scope, set `C8_OIDC_SCOPES` |
| `code_exchange_failed` | The client secret is wrong or has expired |
| `invalid_id_token` | The client ID is wrong, or the clock of the cluster is |
| `groups_unavailable` | The groups could not be read. Google: is the Cloud Identity API on? GitHub: does the app belong to the organization? |
| `wrong_organization` | The account is not in `C8_OIDC_ORGANIZATION` |
| nothing, but the person sees no products | They signed in, but no role names one of their groups. Setup shows the groups of the last person who signed in |

If nobody gets in, use the break-glass password.

## What Control 8 relies on

- Somebody is known by the provider and their number there, never by a name or an address, because those can change hands.
- Groups are read when somebody signs in. Somebody who leaves a group keeps its role until they sign in again, at most 8 hours later.
- If the groups cannot be read, nobody is signed in, so that no one silently works with fewer or older rights.
- With `C8_OIDC_ORGANIZATION`, only groups of that organization count. A stranger's group with the same name does not.
