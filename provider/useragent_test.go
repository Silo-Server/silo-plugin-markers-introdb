package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// userAgentCapture serves both the lookup and the submit route, recording the
// User-Agent of each request in order.
func userAgentCapture(t *testing.T) (*Provider, *[]string) {
	t.Helper()
	var agents []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		agents = append(agents, r.Header.Get("User-Agent"))
		if r.Method == http.MethodPost {
			_, _ = w.Write([]byte(`{"ok":true,"submissions":[{"id":"abc","status":"pending"}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"tvdb_id":123,"type":"tv","season":1,"episode":2,"intro":[{"start_ms":null,"end_ms":60000}]}`))
	}))
	t.Cleanup(srv.Close)
	c := NewClient("secret-key")
	c.SetBaseURL(srv.URL)
	return NewProvider(c), &agents
}

func submissionRequest(algorithm string) SubmissionRequest {
	return SubmissionRequest{
		Kind:          ItemKindEpisode,
		ExternalIDs:   map[string]string{ExternalIDKeyTVDB: "123"},
		SeasonNumber:  1,
		EpisodeNumber: 2,
		Segment:       MarkerKindIntro,
		Start:         nil,
		End:           ptrDur(60 * time.Second),
		Duration:      30 * time.Minute,
		Algorithm:     algorithm,
	}
}

func TestSubmitMarkerNamesTheDetectionAlgorithmInTheUserAgent(t *testing.T) {
	// TheIntroDB stores a submission's User-Agent as its source, so this is
	// where the detector version has to appear for the community to tell how
	// a marker was produced.
	for _, tc := range []struct {
		name      string
		algorithm string
		want      string
	}{
		{
			name:      "current detector",
			algorithm: "chromaprint:v5",
			want:      "Silo-Server-TheIntroDB-Plugin/1.1 (detection=chromaprint:v5; +https://github.com/Silo-Server/silo-plugin-markers-theintrodb)",
		},
		{
			name:      "superseded detector",
			algorithm: "chromaprint:v4",
			want:      "Silo-Server-TheIntroDB-Plugin/1.1 (detection=chromaprint:v4; +https://github.com/Silo-Server/silo-plugin-markers-theintrodb)",
		},
		{
			name:      "person placed marker",
			algorithm: "manual:v1",
			want:      "Silo-Server-TheIntroDB-Plugin/1.1 (detection=manual:v1; +https://github.com/Silo-Server/silo-plugin-markers-theintrodb)",
		},
		{
			name:      "surrounding space",
			algorithm: "  chromaprint:v5  ",
			want:      "Silo-Server-TheIntroDB-Plugin/1.1 (detection=chromaprint:v5; +https://github.com/Silo-Server/silo-plugin-markers-theintrodb)",
		},
		{
			name:      "no algorithm",
			algorithm: "",
			want:      clientUserAgent,
		},
		{
			// The host owns the alphabet, so an identifier this plugin does not
			// name itself is carried as it is.
			name:      "another host's identifier",
			algorithm: "custom/detector:v1",
			want:      "Silo-Server-TheIntroDB-Plugin/1.1 (detection=custom/detector:v1; +https://github.com/Silo-Server/silo-plugin-markers-theintrodb)",
		},
		{
			// A comment ends at ")" and cannot hold a backslash, so a value the
			// grammar refuses is dropped rather than mangled.
			name:      "unrepresentable value",
			algorithm: "chromaprint:v5) (injected",
			want:      clientUserAgent,
		},
		{
			name:      "backslash",
			algorithm: `chromaprint\v5`,
			want:      clientUserAgent,
		},
		{
			name:      "header injection",
			algorithm: "chromaprint:v5\r\nX-Thing: 1",
			want:      clientUserAgent,
		},
		{
			name:      "non ascii",
			algorithm: "chromaprint:v5\u2713",
			want:      clientUserAgent,
		},
		{
			name:      "over long",
			algorithm: strings.Repeat("v", maxDetectionLength+1),
			want:      clientUserAgent,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, agents := userAgentCapture(t)
			if _, err := p.SubmitMarker(context.Background(), submissionRequest(tc.algorithm)); err != nil {
				t.Fatalf("SubmitMarker: %v", err)
			}
			if got := (*agents)[0]; got != tc.want {
				t.Errorf("submit User-Agent = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestLookupKeepsThePlainClientIdentity(t *testing.T) {
	// Only a submission has a marker whose provenance the host can name. A
	// lookup sends the same identity every other request sends, product token
	// first, so a proxy's rule keeps matching it.
	p, agents := userAgentCapture(t)
	if _, err := p.FetchMarkers(context.Background(), Request{
		Kind:          ItemKindEpisode,
		ExternalIDs:   map[string]string{ExternalIDKeyTVDB: "123"},
		SeasonNumber:  1,
		EpisodeNumber: 2,
		Duration:      30 * time.Minute,
	}); err != nil {
		t.Fatalf("FetchMarkers: %v", err)
	}
	if got := (*agents)[0]; got != clientUserAgent {
		t.Errorf("lookup User-Agent = %q, want %q", got, clientUserAgent)
	}
	if !strings.HasPrefix((*agents)[0], "Silo-Server-TheIntroDB-Plugin/1.1 ") {
		t.Errorf("User-Agent = %q, want the product token first", (*agents)[0])
	}
}
