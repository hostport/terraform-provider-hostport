---
page_title: "hostport_iam_pool Resource - hostport"
subcategory: ""
description: |-
  A Hostport Identity Pool, managed through the desired-state API.
---

# hostport_iam_pool (Resource)

A Hostport Identity Pool, managed through the desired-state API.

## Schema

### Required

- `name` (String) Unique in the project and set at create.
- `project_id` (String) The project the resource is in.

### Optional

- `auth` (Attributes) How its users sign up and sign in. (see [below for nested schema](#nestedatt--auth))
- `branding` (Attributes) How hosted sign-in looks. (see [below for nested schema](#nestedatt--branding))
- `clients` (Attributes List) Its OAuth clients, in alphabetical order of name. A client the list leaves out is removed, and one the pool lacks is made; a client's secret is never in the file and is shown on the pool's page. A new pool is made with one client, named client. Written whole: the list stated replaces the one the resource has. (see [below for nested schema](#nestedatt--clients))
- `domains` (List of String) The custom login domains it answers on, lowercase, in alphabetical order. Each is verified in the pool it is added to.
- `enabled` (Boolean) Whether its users can sign in. Off turns away hosted sign-in, sign-up and token grants until it is on again, and deletes nothing.
- `hooks` (Attributes) The functions that run at its sign-up, sign-in and token issue, each by name. (see [below for nested schema](#nestedatt--hooks))
- `plan` (String) The plan it is on, by name, such as Pro. Defaults to the Identity Pool default plan. The plan sets two-factor sign-in, how many OAuth clients it may have and whether hosted sign-in shows Hostport's badge.
- `region` (String) The region the pool runs in, set when it is created. Defaults to the blueprint's region.
- `slug` (String) The pool's login subdomain, unique in its region, set when it is created. Left out, the pool takes one from its name.

### Read-Only

- `id` (String) The resource's id.
- `owner` (String) What manages the resource: terraform/&lt;owner_label&gt; once this provider creates or imports it.
- `state` (String) The resource's state, such as Active or Degraded.

<a id="nestedatt--auth"></a>
### Nested Schema for `auth`

Optional:

- `email_otp_enabled` (Boolean) Whether users may get a one-time code by email as a second factor. Turning it on takes a plan with two-factor sign-in.
- `email_verification_required` (Boolean) Whether users confirm their email address before they first sign in.
- `mfa_enabled` (Boolean) Whether users may sign in with an authenticator app as a second factor. Turning it on takes a plan with two-factor sign-in.
- `mfa_required` (Boolean) Whether a second factor is required at sign-in, not only offered, which also turns mfaEnabled on. Turning it on takes a plan with two-factor sign-in.
- `password_reset_enabled` (Boolean) Whether hosted sign-in offers to reset a forgotten password.
- `signup_enabled` (Boolean) Whether people may sign themselves up. Off, only users added to the pool can sign in.

<a id="nestedatt--branding"></a>
### Nested Schema for `branding`

Optional:

- `logo_url` (String) The logo hosted sign-in shows, an absolute https URL, or "" for none.
- `primary_color` (String) The accent color hosted sign-in uses, such as #1f6feb, or "" for none.
- `product_name` (String) The product name hosted sign-in shows, at most 200 characters, or "" for the pool's own name.

<a id="nestedatt--clients"></a>
### Nested Schema for `clients`

Optional:

- `grants` (List of String) The grants it may use, in alphabetical order: authorization_code, client_credentials (a confidential client's), device_code and refresh_token. Set when the client is made. Required in each entry.
- `name` (String) Its name, unique in the pool, which an identity attachment names: 1-63 lowercase letters, digits or hyphens, starting with a letter. Required in each entry.
- `redirect_uris` (List of String) Where sign-in may send its users back, in alphabetical order, each an absolute https URI without a fragment, or http on localhost. The callback an identity attachment registers for its web app is the attachment's, not the file's. Left out, it has none.
- `scopes` (List of String) The scopes it may ask for with client credentials, in alphabetical order. Left out, it may ask for none.
- `type` (String) public, for a browser or native app that signs in with PKCE and holds no secret, or confidential, for a server that holds one. Set when the client is made. Required in each entry.

<a id="nestedatt--hooks"></a>
### Nested Schema for `hooks`

Optional:

- `post_login` (String) The function, by name, that runs when a sign-in completes and may add claims to its tokens, or "" for none. If it cannot answer, the tokens are issued without them.
- `pre_signup` (String) The function, by name, that runs before a person signs themselves up and may turn them away, or "" for none. If it cannot answer, the sign-up is turned away.
- `pre_token` (String) The function, by name, that runs whenever a user's token is issued and may add claims to it, or "" for none. If it cannot answer, the token is issued without them.

## Import

```terraform
import {
  to = hostport_iam_pool.example
  id = "<id>" # or "<project_id>/<name>"
}
```

An import records Terraform as the owner when the plan runs, and is refused for a resource another owner holds.
