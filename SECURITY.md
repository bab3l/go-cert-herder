# Security policy

## Reporting a vulnerability

Please do not open a public issue, pull request or discussion for a security problem.

Report it privately: [open a security advisory](https://github.com/bab3l/go-cert-herder/security/advisories/new)
(the **Security** tab, **Report a vulnerability**). Only the maintainer sees it.

Include the version, how you run it, what an attacker needs and gets, and steps to reproduce. Never send
real private keys, tokens or passwords: replace them with test values.

go-cert-herder has one maintainer. Expect an answer within 7 days. A fix is released as soon as it is ready,
with an advisory that credits you, unless you prefer not to be named. Please keep the problem private until
then, and tell us if you plan to publish on a certain date.

## Supported versions

Only the latest release gets security fixes.

## What is in scope

The client library: for example, credentials or private keys that reach logs or error messages, or requests
that go to another host than the configured one. Report problems of the server at
[cert-herder](https://github.com/bab3l/cert-herder/security/advisories/new).
