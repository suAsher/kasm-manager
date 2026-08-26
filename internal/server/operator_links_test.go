package server

import (
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	kasmv1alpha1 "wellspiking.ai/platform/kasm-manager/api/v1alpha1"
)

func TestOperatorLinkTTL(t *testing.T) {
	day := 24 * time.Hour
	configured := func(d time.Duration) kasmv1alpha1.PortalConfig {
		return kasmv1alpha1.PortalConfig{OperatorLinkTTL: &metav1.Duration{Duration: d}}
	}

	tests := []struct {
		name           string
		requestedHours int
		portal         kasmv1alpha1.PortalConfig
		want           time.Duration
	}{
		{
			name:           "explicit request wins",
			requestedHours: 48,
			portal:         configured(30 * day),
			want:           48 * time.Hour,
		},
		{
			name:   "falls back to the cluster setting",
			portal: configured(14 * day),
			want:   14 * day,
		},
		{
			name: "falls back to the manager default when nothing is set",
			want: 0,
		},
		{
			// A management link cannot be revoked on its own, so its lifetime is
			// the only bound on a leak. A typo must not defeat that.
			name:           "clamps an over-long request",
			requestedHours: 365 * 24,
			want:           maxOperatorLinkTTL,
		},
		{
			name:   "clamps an over-long cluster setting",
			portal: configured(365 * day),
			want:   maxOperatorLinkTTL,
		},
		{
			name:           "ignores a negative request",
			requestedHours: -5,
			portal:         configured(7 * day),
			want:           7 * day,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := operatorLinkTTL(test.requestedHours, test.portal); got != test.want {
				t.Fatalf("operatorLinkTTL() = %s, want %s", got, test.want)
			}
		})
	}
}
