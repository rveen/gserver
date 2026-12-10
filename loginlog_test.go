package gserver

import (
	"bytes"
	"context"
	"log"
	"strings"
	"testing"
)

// A login attempt must never write the password to the log.
func TestLoginDoesNotLogPassword(t *testing.T) {
	var buf bytes.Buffer
	orig := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(orig)

	const pass = "s3cret-Pa55word"
	for _, userdb := range []string{"sql", "htaccess", "unknown"} {
		srv := &Server{}
		srv.authenticate(context.Background(), legacyLoginMethods(userdb, srv), "", "ana", pass, "127.0.0.1:1")
	}
	if strings.Contains(buf.String(), pass) {
		t.Errorf("password found in log output:\n%s", buf.String())
	}
	if !strings.Contains(buf.String(), `"ana"`) {
		t.Errorf("expected the user name in the log, got:\n%s", buf.String())
	}
}
