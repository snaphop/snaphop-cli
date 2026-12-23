# 0019 — Offer only the hybrid post-quantum key exchange, and refuse anything else

Accepted 2026-12-23. Carries out Stack ADR 0005 and owner decision 12 of Stack ADR 0022.

## Context

Go's TLS client offers `X25519MLKEM768` by default, but also the classical groups, so a server or a proxy in between
can settle on a classical exchange, and a token recorded today could be read once such an exchange is broken.

## Decision

- Every https request is TLS 1.3, offers `X25519MLKEM768` alone, and checks after the handshake that the
  connection used it (`VerifyConnection`), so no configuration can settle on less. There is no opt-out variable.
- A handshake that fails because the server has no version or group in common, or because its certificate is not
  trusted, or that settled on another exchange, is `TLS_REFUSED`, exit 4, with `outcomeKnown` true: no request is
  sent before the handshake ends. The hint says a proxy that intercepts TLS classically blocks this program.
- Plain http goes only to a loopback address, with `localhost` dialled at `127.0.0.1` or `::1`, for a local plane or
  a contained VM's forwarder to its proxy. Redirects are never followed.

## Consequences

- `TestOnlyTheHybridExchangeIsOffered` runs servers that offer only classical groups, only TLS 1.2, an untrusted
  certificate, and the hybrid among others; only the last reaches the request.
- A network whose proxy intercepts TLS with a classical exchange cannot use this program until the proxy offers the
  hybrid, or a later ADR defines an opt-out the owner allows.
- #1123's inventory records this use.
