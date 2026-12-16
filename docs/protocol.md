# Protocol: nn-account

## What runs in Go

- NNAS: `/v1/api/oauth20/access_token/generate`, `/v1/api/provider/{nex_token,service_token}/@me`,
  `POST /v1/api/people` (registration), people lookup, `admin/time`,
  `support/validate/email`
- gRPC v2: `GetUserData`, `GetNEXPassword`, `ExchangeNEXTokenForUserData`
  (with the PRD-mandated game-server audience + token-type checks upstream lacked)
- Console credentials: transformed console secrets are verified by the core's
  adapter-credential domain; no password material is stored or verified here
- Durable invalidation events from the core revoke local tokens (bans/unlinks)

## Console ID lookup

NNID Settings calls `GET /v1/api/admin/mapped_ids` before sign-in. Provide
`input_type`, `output_type` (each `pid` or `user_id`) and a comma-separated
`input`. Each nonempty item produces one `mapped_id` under `mapped_ids`, with
`in_id` and `out_id` in request order. Input usernames are lowercased.
Missing IDs produce HTTP 200 with an empty `out_id`. Missing parameters return
HTTP 400 and a database failure returns HTTP 500. Keep query strings out of logs.

## Diagnosing 3DS Friend List sign-in

NASC uses HTTP 200 for both successful and rejected requests. Match the attempt
time to the adapter log. A rejection includes the protocol code and a fixed reason.
For example, `identity_missing` means no matching NEX identity was found, while
`device_unproven` means an unknown device supplied no accepted proof.
Code 102 alone cannot distinguish either case from a disabled account.
`NASC friends login code=001` means the adapter issued a token. Check the
friends service separately for the next stage. These log messages omit account
IDs, device details, forms, tokens and credentials.

## Bans

An account banned in the OpenPak admin is refused everywhere this adapter vouches for it
([`website/docs/ban-lookup.md`](../../../../../platforms/core/infra/website/docs/ban-lookup.md)): NNAS sign-in, token refresh and
every bearer call answer NNID error 0108 "Account has been banned"; NASC answers 102; the v2
gRPC (`GetNEXPassword`, `GetNEXData`, token exchanges, `GetUserData`) refuses with
InvalidArgument "Account is banned or deleted", which the NEX game servers turn into
`RendezVous::AccountDisabled`; `ValidateIndependentServiceToken` answers invalid. The core is
asked on every call (no cache), and `account_banned` revokes local tokens.

## Deferred (M4)

Console email-confirm trio, `/@me` profile update, and certificate signature crypto with
operator keys (reasons in `M0-INVENTORY.md`). Everything a pinned Wii U/3DS client needs for
register, sign-in, NEX token and identity exchange runs in Go. The TypeScript tree under
`src/` is the upstream reference; the image builds only `cmd/nn-account`. It serves NNAS HTTP
and the Pretendo-compatible `account.v2.AccountService` gRPC consumed by nn-friends.
