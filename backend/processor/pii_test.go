package processor

import (
	"testing"

	"github.com/alma/assignment/models"
)

func TestDetectPIIs_Email(t *testing.T) {
	piis := detectPIIs(`{"email": "john.doe@email.com"}`)
	assertContainsPII(t, piis, models.PIITypeEmail)
	assertNotContainsPII(t, piis, models.PIITypePhone)
	assertNotContainsPII(t, piis, models.PIITypeCreditCard)
	assertNotContainsPII(t, piis, models.PIITypePassword)
}

func TestDetectPIIs_Phone(t *testing.T) {
	piis := detectPIIs(`{"phone": "+1-555-123-4567"}`)
	assertContainsPII(t, piis, models.PIITypePhone)
	assertNotContainsPII(t, piis, models.PIITypeEmail)
}

func TestDetectPIIs_CreditCard(t *testing.T) {
	piis := detectPIIs(`{"credit_card": {"number": "4532015112830366", "expiry": "12/25", "cvv": "123"}}`)
	assertContainsPII(t, piis, models.PIITypeCreditCard)
	assertNotContainsPII(t, piis, models.PIITypeEmail)
}

func TestDetectPIIs_Password(t *testing.T) {
	piis := detectPIIs(`{"username": "johndoe", "password": "secret123"}`)
	assertContainsPII(t, piis, models.PIITypePassword)
	assertNotContainsPII(t, piis, models.PIITypeEmail)
}

func TestDetectPIIs_MultiplePIIs(t *testing.T) {
	piis := detectPIIs(
		`{"username": "johndoe", "email": "john.doe@email.com", "password": "secret123", "phone": "+1-555-123-4567"}`,
		`{"credit_card": {"number": "4532015112830366"}}`,
	)
	assertContainsPII(t, piis, models.PIITypeEmail)
	assertContainsPII(t, piis, models.PIITypePhone)
	assertContainsPII(t, piis, models.PIITypeCreditCard)
	assertContainsPII(t, piis, models.PIITypePassword)
}

func TestDetectPIIs_NoPII(t *testing.T) {
	piis := detectPIIs(`{"user_id": "user-789", "product_id": "prod-001", "quantity": 2}`)
	if len(piis) != 0 {
		t.Errorf("expected no PIIs, got %v", piis)
	}
}

func TestDetectPIIs_EmptyInput(t *testing.T) {
	piis := detectPIIs()
	if piis != nil {
		t.Errorf("expected nil, got %v", piis)
	}

	piis = detectPIIs("")
	if piis != nil {
		t.Errorf("expected nil for empty string, got %v", piis)
	}
}

func TestDetectPIIs_EmailInQueryValues(t *testing.T) {
	piis := detectPIIs(`["johndoe", "john.doe@email.com", "+1-555-123-4567"]`)
	assertContainsPII(t, piis, models.PIITypeEmail)
	assertContainsPII(t, piis, models.PIITypePhone)
}

func TestDetectPIIs_QueuePayloadWithEmail(t *testing.T) {
	piis := detectPIIs(`{"user_id": "user-789", "email": "john.doe@email.com", "type": "order_confirmation"}`)
	assertContainsPII(t, piis, models.PIITypeEmail)
	assertNotContainsPII(t, piis, models.PIITypePhone)
}

func assertContainsPII(t *testing.T, piis []models.PIIType, expected models.PIIType) {
	t.Helper()
	for _, p := range piis {
		if p == expected {
			return
		}
	}
	t.Errorf("expected PIIs to contain %s, got %v", expected, piis)
}

func assertNotContainsPII(t *testing.T, piis []models.PIIType, unexpected models.PIIType) {
	t.Helper()
	for _, p := range piis {
		if p == unexpected {
			t.Errorf("expected PIIs to NOT contain %s, got %v", unexpected, piis)
			return
		}
	}
}
