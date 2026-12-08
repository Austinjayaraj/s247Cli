package auth

import (
	"regexp"
	"testing"
)

func TestS256ChallengeRFC7636Vector(t *testing.T) {
	// RFC 7636 Appendix B.
	got := S256Challenge("dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk")
	if got != "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM" {
		t.Fatalf("got %s", got)
	}
}

func TestNewPKCE(t *testing.T) {
	unreserved := regexp.MustCompile(`^[A-Za-z0-9\-._~]{43,128}$`)
	a, err := NewPKCE()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := NewPKCE()
	if !unreserved.MatchString(a.Verifier) {
		t.Errorf("verifier not RFC 7636 compliant: %q", a.Verifier)
	}
	if a.Method != "S256" || a.Challenge != S256Challenge(a.Verifier) {
		t.Errorf("bad challenge: %+v", a)
	}
	if a.Verifier == b.Verifier {
		t.Error("verifiers must be random")
	}
}

func TestNewStateRandom(t *testing.T) {
	s1, _ := NewState()
	s2, _ := NewState()
	if s1 == s2 || len(s1) < 32 {
		t.Errorf("weak state: %q %q", s1, s2)
	}
}
