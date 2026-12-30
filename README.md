# go-cert-herder

Go client for the [cert-herder](https://github.com/bab3l/cert-herder) API.

**Status:** public since 2026-12-30 and before 1.0.

```sh
go get github.com/bab3l/go-cert-herder
```

```go
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"time"

	certherder "github.com/bab3l/go-cert-herder"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	client, err := certherder.New("https://certs.example.com", os.Getenv("CERT_HERDER_API_KEY"))
	if err != nil {
		log.Fatal(err)
	}

	cert := certherder.NewCertificateCreate("www", []string{"www.example.com"})
	cert.SetProviderKind(certherder.PROVIDERKIND_ACME)
	cert.SetAcmeProvider(certherder.ACMEPROVIDER_LETSENCRYPT)
	cert.SetChallengeType(certherder.CHALLENGETYPE_DNS_01)
	created, _, err := client.CertificatesAPI.CreateCertificate(ctx).
		CertificateCreate(*cert).
		IdempotencyKey(certherder.NewIdempotencyKey()).
		Execute()
	if err != nil {
		log.Fatal(err)
	}

	job, _, err := client.CertificatesAPI.IssueCertificate(ctx, created.Id).Execute()
	if err != nil {
		log.Fatal(err)
	}
	if _, err := client.WaitForJob(ctx, job.Id); err != nil {
		log.Fatal(err)
	}

	for c, err := range certherder.All(client.CertificatesAPI.ListCertificates(ctx)) {
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(c.Name, c.Status)
	}
}
```

## Support and compatibility

| Library | cert-herder |
| --- | --- |
| 0.1 | 0.3 and 0.4; 0.1 and 0.2 with less, see below |

There is one maintainer. Only the latest release gets fixes. Report problems as
[issues](https://github.com/bab3l/go-cert-herder/issues/new/choose), and
vulnerabilities [privately](SECURITY.md).

## Server versions

The client is made from the API of cert-herder 0.3.0. It works with 0.4, which
keeps that API, and with 0.1.0 and
0.2.0, which do not have what 0.3.0 added: they answer a list with everything,
ignore its filters and the `Idempotency-Key`, and have no
`GET /api/v1/version`. `client.CheckServer(ctx)` tells them apart and returns
the version.

Fields and enum values that a newer server adds are accepted. Unknown fields are
in `AdditionalProperties`, and `IsValid()` tells whether an enum value is known.

## Updating objects

A `PATCH` changes only what is sent:

```go
patch := certherder.CertificatePatch{}
patch.SetConsumerIdNil()                 // null: no consumer
patch.SetRenewalLeadSeconds(86400)       // a value
patch.DestinationIds = []string{}        // an empty list; nil is not sent
patch.Metadata = &map[string]string{}    // an empty map; nil is not sent
patch.SetRevision(current.Revision)      // fail if someone else changed it
_, _, err := client.CertificatesAPI.PatchCertificate(ctx, current.Id).CertificatePatch(patch).Execute()
```

Fields that `null` clears have `SetXNil`. Text fields are cleared with `""`.

An issuer's `config` is one `IssuerConfig` for all types; its fields say which
type they belong to. A `PATCH` changes it field by field: fields that are not
sent keep their value.

## Errors

```go
switch {
case certherder.IsNotFound(err):
case certherder.ErrorCode(err) == "changed": // read again and retry
case certherder.IsConflict(err):
case err != nil: // "400 Bad Request invalid: ..."
}
```

## Retries, secrets and debugging

`GET`, `HEAD`, `DELETE` and requests with an `Idempotency-Key` are sent again
after a connection error or a 429, 502, 503 or 504 (`WithRetries`). Other
requests are sent once. The HTTP client's timeout, two minutes by default,
covers all attempts of a request and the waits between them.

`WaitForJob` also waits while the server retries a failed job, which can take
15 minutes or more; `StopAtFirstFailure()` returns at the first failed attempt.

The API key is sent only to the server's host, and redirects are not followed.
`WithDebug(true)` logs requests without credential headers and bodies. Printing
the client, its configuration or a type that holds a secret hides the secret;
the fields themselves are of course readable.

## Development

See [CONTRIBUTING.md](CONTRIBUTING.md). Licensed under the
[Mozilla Public License 2.0](LICENSE).
