package main

import (
	"errors"
	"testing"

	"github.com/wiebe-xyz/spanbarn/internal/auth"
)

// A pod whose database did not open cannot judge a stored key, so it must not
// refuse it; the static key does not need the database.
func TestUnopenedKeyLookupGivesNoVerdictAndKeepsTheStaticKey(t *testing.T) {
	cause := errors.New("attempt to write a readonly database (264)")
	authorizer := auth.NewAuthorizer(auth.HashKey("static-key"), unopenedKeyLookup{cause: cause}, nil)

	_, err := authorizer.AuthorizeIdentity("stored-key")
	if !errors.Is(err, auth.ErrKeyLookupFailed) || errors.Is(err, auth.ErrUnauthorized) {
		t.Fatalf("stored key: err = %v, want a lookup failure", err)
	}
	if _, err := authorizer.AuthorizeIdentity("static-key"); err != nil {
		t.Fatalf("static key: %v", err)
	}
}
