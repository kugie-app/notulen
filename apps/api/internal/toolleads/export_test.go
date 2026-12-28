package toolleads

import "github.com/google/uuid"

// CSVText is exported for tests.
var CSVText = csvText

// SetVerifyURL points Turnstile checks at a fake and returns the undo.
func SetVerifyURL(u string) func() {
	old := verifyURL
	verifyURL = u
	return func() { verifyURL = old }
}

// UnsubscribeToken returns the token an email to the lead carries.
func UnsubscribeToken(secret string, id uuid.UUID) string {
	return newToken(secret, purposeUnsubscribe, id)
}
