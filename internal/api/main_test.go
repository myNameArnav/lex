package api

import (
	"os"
	"testing"
	"time"

	"lex/internal/store"
)

// TestMain hashes passwords at bcrypt.MinCost: DefaultCost makes every
// user created and login tried slow, far slower under -race. It also looks
// for intros and credits to skip more often than once a second, which the
// tests of a TV mostly spent waiting for.
func TestMain(m *testing.M) {
	store.UseMinPasswordCostForTests()
	screenSkipCheck = 200 * time.Millisecond
	os.Exit(m.Run())
}
