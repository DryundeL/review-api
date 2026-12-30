package command

import (
	"testing"
	"unicode/utf8"
)

// Telegram refuses an invoice with a longer description.
func TestInvoiceDescriptionFitsTelegram(t *testing.T) {
	t.Parallel()
	for _, text := range []string{invoiceDescriptionRU, invoiceDescriptionEN} {
		if n := utf8.RuneCountInString(text); n < 1 || n > 255 {
			t.Errorf("%d characters: %s", n, text)
		}
	}
}
