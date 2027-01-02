# Mihomo ordinary DNS upstreams

The Master setting `mihomo_dns_nameservers` accepts up to eight resolver endpoints, one per line (commas and semicolons are also accepted).

Supported values:

- IPv4 or IPv6 literal addresses, using Mihomo's default UDP transport, for example `223.5.5.5` or `2606:4700:4700::1111`.
- Explicit plaintext transports with literal IP endpoints, for example `udp://223.5.5.5:53` or `tcp://[2606:4700:4700::1111]:53`.
- Encrypted DoH, DoT, and DoQ endpoints, for example `https://dns.example/dns-query` or `tls://1.1.1.1:853`.

Routing defaults are explicit and transport-sensitive:

- Plain IP, UDP, and TCP DNS endpoints are emitted with `#DIRECT`.
- DoH, DoT, and DoQ endpoints are emitted with `#PROXY`.
- An endpoint may explicitly end in `#DIRECT` or `#PROXY` in a node-provided DNS policy.
- Hostnames are not accepted for plaintext UDP/TCP endpoints; use a literal IP to avoid bootstrap loops.
- Bootstrap DNS remains a separate setting and continues to require `tls://` literal IP endpoints. It is used for proxy/controller hostname bootstrap, not ordinary client queries.

The no-authorized-proxy path remains fail-closed: ordinary DNS resolvers are removed and Mihomo returns REFUSED. Fake-IP behavior, the `+.v2net.cc` exclusion, and the `DOMAIN-SUFFIX,v2net.cc,DIRECT` routing exception are unchanged.
