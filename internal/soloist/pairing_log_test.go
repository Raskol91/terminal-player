package soloist

import "testing"

func TestPairingLogReportsRejectionAcrossChunks(t *testing.T) {
	for _, parts := range [][]string{
		{"ready to pair\nspotify returned session_access_", "denied\n"},
		{"login failed: make sure --api-key is valid\n"},
	} {
		count := 0
		log := &pairingLog{notify: func() { count++ }}
		for _, part := range parts {
			_, _ = log.Write([]byte(part))
		}
		_, _ = log.Write([]byte("repeated session_access_denied\n"))
		if count != 1 {
			t.Fatalf("got %d rejections, want one", count)
		}
	}
}
