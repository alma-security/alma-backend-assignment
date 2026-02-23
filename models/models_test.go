package models

import (
	"testing"
)

func TestParsePIIs_ValidJSON(t *testing.T) {
	piis := ParsePIIs(`["EMAIL","PHONE","CREDIT_CARD","PASSWORD"]`)
	if len(piis) != 4 {
		t.Fatalf("expected 4 PIIs, got %d", len(piis))
	}
	expected := []PIIType{PIITypeEmail, PIITypePhone, PIITypeCreditCard, PIITypePassword}
	for i, e := range expected {
		if piis[i] != e {
			t.Errorf("piis[%d]: expected %s, got %s", i, e, piis[i])
		}
	}
}

func TestParsePIIs_EmptyString(t *testing.T) {
	piis := ParsePIIs("")
	if piis != nil {
		t.Errorf("expected nil for empty string, got %v", piis)
	}
}

func TestParsePIIs_EmptyArray(t *testing.T) {
	piis := ParsePIIs("[]")
	if piis != nil {
		t.Errorf("expected nil for empty array, got %v", piis)
	}
}

func TestParsePIIs_InvalidJSON(t *testing.T) {
	piis := ParsePIIs("not-json")
	if piis != nil {
		t.Errorf("expected nil for invalid JSON, got %v", piis)
	}
}

func TestParsePIIs_SingleElement(t *testing.T) {
	piis := ParsePIIs(`["EMAIL"]`)
	if len(piis) != 1 {
		t.Fatalf("expected 1 PII, got %d", len(piis))
	}
	if piis[0] != PIITypeEmail {
		t.Errorf("expected EMAIL, got %s", piis[0])
	}
}

func TestEncodePIIs_NonEmpty(t *testing.T) {
	encoded := EncodePIIs([]PIIType{PIITypeEmail, PIITypePhone})
	expected := `["EMAIL","PHONE"]`
	if encoded != expected {
		t.Errorf("expected %s, got %s", expected, encoded)
	}
}

func TestEncodePIIs_Empty(t *testing.T) {
	encoded := EncodePIIs([]PIIType{})
	if encoded != "[]" {
		t.Errorf("expected [], got %s", encoded)
	}
}

func TestEncodePIIs_Nil(t *testing.T) {
	encoded := EncodePIIs(nil)
	if encoded != "[]" {
		t.Errorf("expected [], got %s", encoded)
	}
}

func TestEncodePIIs_RoundTrip(t *testing.T) {
	original := []PIIType{PIITypeEmail, PIITypeCreditCard, PIITypePassword}
	encoded := EncodePIIs(original)
	decoded := ParsePIIs(encoded)
	if len(decoded) != len(original) {
		t.Fatalf("round-trip length mismatch: expected %d, got %d", len(original), len(decoded))
	}
	for i, o := range original {
		if decoded[i] != o {
			t.Errorf("round-trip mismatch at %d: expected %s, got %s", i, o, decoded[i])
		}
	}
}

func TestEncodePIIs_SingleElement(t *testing.T) {
	encoded := EncodePIIs([]PIIType{PIITypeCreditCard})
	expected := `["CREDIT_CARD"]`
	if encoded != expected {
		t.Errorf("expected %s, got %s", expected, encoded)
	}
}
