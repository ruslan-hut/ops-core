package paymentreq

import "testing"

func TestCheckIBAN(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want Check
	}{
		{"Ukrainian", "UA213223130000026007233566001", CheckPassed},
		{"Ukrainian in groups, lower case", "ua21 3223 1300 0002 6007 2335 6600 1", CheckPassed},
		{"another Ukrainian", "UA903052992990004149123456789", CheckPassed},
		{"German", "DE89370400440532013000", CheckPassed},
		{"letters in the account part", "GB82WEST12345698765432", CheckPassed},
		{"empty", "  ", CheckSkipped},
		{"one digit changed", "UA213223130000026007233566002", CheckFailed},
		{"two digits swapped", "UA213223130000026007233565601", CheckFailed},
		{"check digits changed", "UA223223130000026007233566001", CheckFailed},
		{"Ukrainian one digit short", "UA21322313000002600723356600", CheckFailed},
		{"no country", "21322313000002600723356600100", CheckFailed},
		{"letter in check digits", "UA2A3223130000026007233566001", CheckFailed},
		{"Cyrillic letter", "UА213223130000026007233566001", CheckFailed},
		{"punctuation", "UA21-3223130000026007233566001", CheckFailed},
		{"too short", "UA2132231300", CheckFailed},
		{"never issued check digits", "UA013223130000026007233566001", CheckFailed},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := CheckIBAN(tc.in); got != tc.want {
				t.Errorf("CheckIBAN(%q) = %s, want %s", tc.in, got, tc.want)
			}
		})
	}
}

func TestCheckTaxCode(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want Check
	}{
		// ЄДРПОУ: large public companies, both weight sets.
		{"ЄДРПОУ below 30 mln", "14360570", CheckPassed},
		{"ЄДРПОУ with leading zeros", "00032129", CheckPassed},
		{"ЄДРПОУ between 30 and 60 mln", "31316718", CheckPassed},
		{"ЄДРПОУ above 40 mln", "43968079", CheckPassed},
		{"ЄДРПОУ via the second pass", "10000062", CheckPassed},
		{"ЄДРПОУ where the second pass gives 10", "10000640", CheckPassed},
		{"ЄДРПОУ with spaces", " 1436 0570 ", CheckPassed},
		{"ЄДРПОУ last digit changed", "14360571", CheckFailed},
		{"ЄДРПОУ two digits swapped", "14630570", CheckFailed},
		{"ЄДРПОУ second weight set, digit changed", "31316719", CheckFailed},
		// РНОКПП: synthetic numbers built by the rule, not real people.
		{"РНОКПП", "3123456789", CheckPassed},
		{"РНОКПП another", "2789012348", CheckPassed},
		{"РНОКПП with a negative sum", "9000000002", CheckPassed},
		{"РНОКПП last digit changed", "3123456780", CheckFailed},
		{"РНОКПП two digits swapped", "3213456789", CheckFailed},
		// Codes this check does not judge.
		{"empty", "", CheckSkipped},
		{"ID card number", "123456789", CheckSkipped},
		{"passport", "АА123456", CheckSkipped},
		{"VAT number", "143605726546", CheckSkipped},
		{"letters mixed in", "1436O570", CheckSkipped},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := CheckTaxCode(tc.in); got != tc.want {
				t.Errorf("CheckTaxCode(%q) = %s, want %s", tc.in, got, tc.want)
			}
		})
	}
}
