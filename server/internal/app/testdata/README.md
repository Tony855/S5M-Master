# Agent DNS compatibility fixtures

These YAML files are versioned interoperability test vectors consumed by the Master Controller's DNS contract tests and the isolated SmartDNS ingress lab. They are not Agent runtime source files and must not be used to build or deploy an Agent.

Source snapshot: `Tony855/S5M-Agent-SmartDNS` main at `5b1ffe40de14424a08d4d375dad1fd600bb95981`.

When the Agent's public DNS behavior changes, update these fixtures deliberately and review the corresponding Controller compatibility tests. Do not copy the Agent runtime tree into this repository.
