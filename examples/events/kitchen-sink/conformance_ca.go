package main

import (
	"crypto/x509"
	"fmt"
	"os"

	"github.com/panyam/mcpkit/experimental/ext/events"
)

// conformanceCA is --conformance-ca, a PEM file of CA certificates. Empty
// trusts the system roots only.
//
// The events conformance suite can serve its webhook receiver over https,
// with a certificate signed by a CA it keeps in EVENTS_RECEIVER_CA_DIR. Over
// https a receiver can confirm intent with its well-known document, so this
// flag also turns on WithWellKnownReceiverDocs. Without the flag the fixture
// refuses the receiver's certificate.
var conformanceCA string

// conformanceCAOptions turns --conformance-ca into registry options, or none
// when the flag is empty. The CA is added to the system roots, so public
// receivers still verify.
func conformanceCAOptions() ([]events.WebhookOption, error) {
	if conformanceCA == "" {
		return nil, nil
	}
	pem, err := os.ReadFile(conformanceCA)
	if err != nil {
		return nil, err
	}
	pool, err := x509.SystemCertPool()
	if err != nil {
		pool = x509.NewCertPool()
	}
	if !pool.AppendCertsFromPEM(pem) {
		return nil, fmt.Errorf("%s holds no PEM certificate", conformanceCA)
	}
	return []events.WebhookOption{
		events.WithWebhookRootCAs(pool),
		events.WithWellKnownReceiverDocs(),
	}, nil
}
