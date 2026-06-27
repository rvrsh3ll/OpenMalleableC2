package openmalleable

import (
	"encoding/base64"
	"os"
	"strings"
	"testing"
)

func TestGmailProfileServerRoundTrip(t *testing.T) {
	content, err := os.ReadFile("../../../profiles/gmail.profile")
	if err != nil {
		t.Fatal(err)
	}

	profile := NewMalleableProfile(string(content))
	server := NewMalleableServer(profile)

	metadata := []byte("BEACON-CHECKIN: Computer=DESKTOP User=Admin PID=123 OS=Windows Arch=x64 Timestamp=1")
	getRequest := HttpRequest{
		Method: "GET",
		URI:    "http://127.0.0.1:8080/_/scs/mail-static/_/js/?",
		Path:   "/_/scs/mail-static/_/js/",
		Query:  map[string]string{},
		Headers: map[string]string{
			"Cookie": "OSID=" + base64.StdEncoding.EncodeToString(metadata),
		},
	}

	extractedMetadata, err := server.ExtractMetadata(getRequest, "default")
	if err != nil {
		t.Fatal(err)
	}
	if string(extractedMetadata) != string(metadata) {
		t.Fatalf("metadata mismatch: got %q want %q", extractedMetadata, metadata)
	}

	getResponse, err := server.BuildGetResponse([]byte("abc123"), "default")
	if err != nil {
		t.Fatal(err)
	}
	if getResponse.StatusCode != 200 || !strings.Contains(string(getResponse.Body), "abc123") {
		t.Fatalf("unexpected get response: status=%d body=%q", getResponse.StatusCode, getResponse.Body)
	}

	sessionID := []byte("14830")
	output := []byte("TASK-RESULT: ReversedOutput=321cba")
	postRequest := HttpRequest{
		Method: "POST",
		URI:    "http://127.0.0.1:8080/mail/u/0/?ui=d3244c4707&hop=6928632&start=0",
		Path:   "/mail/u/0/",
		Query: map[string]string{
			"ui":    "d3244c4707",
			"hop":   "6928632",
			"start": "0",
		},
		Headers: map[string]string{
			"Cookie": "OSID=" + base64.StdEncoding.EncodeToString(sessionID),
		},
		Body: []byte(base64.StdEncoding.EncodeToString(output)),
	}

	extractedSessionID, err := server.ExtractSessionID(postRequest, "default")
	if err != nil {
		t.Fatal(err)
	}
	if string(extractedSessionID) != string(sessionID) {
		t.Fatalf("session id mismatch: got %q want %q", extractedSessionID, sessionID)
	}

	extractedOutput, err := server.ExtractOutput(postRequest, "default")
	if err != nil {
		t.Fatal(err)
	}
	if string(extractedOutput) != string(output) {
		t.Fatalf("output mismatch: got %q want %q", extractedOutput, output)
	}

	postResponse, err := server.BuildPostResponse([]byte("CONFIRMED"), "default")
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := base64.StdEncoding.DecodeString(string(postResponse.Body))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(decoded), "CONFIRMED") {
		t.Fatalf("post response did not include confirmation: %q", decoded)
	}
}
