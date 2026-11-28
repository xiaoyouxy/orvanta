package domain

import (
	"testing"

	"github.com/dujiao-next/internal/constants"
)

func TestStatusConsistencyRefundWindows(t *testing.T) {
	for _, test := range []struct {
		name, local, upstream string
		want                  bool
	}{
		{"canceled refunded", constants.ProcurementStatusCanceled, "refunded", true},
		{"canceled partial refund", constants.ProcurementStatusCanceled, "partially_refunded", true},
		{"canceled normalization", constants.ProcurementStatusCanceled, "  CaNcElLeD  ", true},
		{"fulfilled partial refund", constants.ProcurementStatusFulfilled, "partially_refunded", true},
		{"completed refunded", constants.ProcurementStatusCompleted, "refunded", true},
		{"accepted partial refund", constants.ProcurementStatusAccepted, "partially_refunded", false},
		{"submitted refunded", constants.ProcurementStatusSubmitted, "refunded", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := IsStatusConsistent(test.local, test.upstream); got != test.want {
				t.Fatalf("isStatusConsistent(%q, %q)=%v want %v", test.local, test.upstream, got, test.want)
			}
		})
	}
}

func TestV2FailedDefinitiveReconciliation(t *testing.T) {
	for _, test := range []struct {
		name, local, upstream string
		want                  bool
	}{
		{"failed_definitive vs failed", constants.ProcurementStatusFailedDefinitive, "failed", true},
		{"failed_definitive vs rejected", constants.ProcurementStatusFailedDefinitive, "rejected", true},
		{"failed_definitive vs provision_failed", constants.ProcurementStatusFailedDefinitive, "provision_failed", true},
		{"failed_definitive vs failed normalized", "  FAILED_DEFINITIVE ", "  Failed  ", true},
		{"failed_definitive vs completed", constants.ProcurementStatusFailedDefinitive, "completed", false},
		{"failed_definitive vs pending", constants.ProcurementStatusFailedDefinitive, "pending", false},
		{"failed_definitive vs processing", constants.ProcurementStatusFailedDefinitive, "processing", false},
		{"failed_definitive vs fulfilled", constants.ProcurementStatusFailedDefinitive, "fulfilled", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := IsStatusConsistent(test.local, test.upstream); got != test.want {
				t.Fatalf("IsStatusConsistent(%q, %q) = %v, want %v", test.local, test.upstream, got, test.want)
			}
		})
	}
}
