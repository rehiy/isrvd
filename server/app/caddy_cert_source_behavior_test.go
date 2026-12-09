package app

import (
	"testing"

	"isrvd/server/service/caddy"
)

func TestCaddyCertSourceAdapter(t *testing.T) {
	_, svc, fake := newCaddyHandlerApp(t)
	source := caddyCertSource{svc: svc}
	certs, _, err := source.CertList(t.Context())
	if err != nil || certs == nil {
		t.Fatalf("CertList = %+v (%v)", certs, err)
	}
	if err := svc.CertCreate(t.Context(), caddy.CertForm{Source: caddy.CertSourceFile, Certificate: "cert.pem", KeyContent: "key.pem"}); err != nil {
		t.Fatal(err)
	}
	certs, _, err = source.CertList(t.Context())
	if err != nil || len(certs) != 1 || certs[0].Key == "" {
		t.Fatalf("CertList with certificate = %+v (%v)", certs, err)
	}
	fake.setFailure(true)
	if _, complete, err := source.CertList(t.Context()); err == nil || complete {
		t.Fatalf("failed CertList = %v, complete = %v", err, complete)
	}
}
