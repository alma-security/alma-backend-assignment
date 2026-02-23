package processor

import (
	"regexp"
	"strings"

	"github.com/alma/assignment/models"
)

var (
	emailRegex      = regexp.MustCompile(`[a-zA-Z0-9._%+\-]+@[a-zA-Z0-9.\-]+\.[a-zA-Z]{2,}`)
	phoneRegex      = regexp.MustCompile(`\+\d[\d\-]{8,}\d`)
	creditCardRegex = regexp.MustCompile(`\b\d{13,19}\b`)
)

// detectPIIs scans the provided text payloads for personally identifiable information
// and returns a deduplicated slice of detected PII types.
func detectPIIs(texts ...string) []models.PIIType {
	combined := strings.Join(texts, " ")
	if combined == "" {
		return nil
	}

	var result []models.PIIType
	seen := make(map[models.PIIType]bool)

	add := func(p models.PIIType) {
		if !seen[p] {
			seen[p] = true
			result = append(result, p)
		}
	}

	if emailRegex.MatchString(combined) {
		add(models.PIITypeEmail)
	}

	if phoneRegex.MatchString(combined) {
		add(models.PIITypePhone)
	}

	if strings.Contains(combined, `"credit_card"`) || creditCardRegex.MatchString(combined) {
		add(models.PIITypeCreditCard)
	}

	if strings.Contains(combined, `"password"`) {
		add(models.PIITypePassword)
	}

	return result
}
