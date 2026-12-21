package neurocats

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"richmond-api/internal/db"
)

func TestWorkerRequestsFailClosed(t *testing.T) {
	for _, token := range []string{"", "secret"} {
		r := gin.New()
		Register(r.Group(""), nil, token)
		for _, path := range []string{"/worker/poll", "/worker/result", "/worker/fail"} {
			w := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, path, nil)
			req.Header.Set("Authorization", "Bearer ")
			r.ServeHTTP(w, req)
			if w.Code != http.StatusUnauthorized {
				t.Fatalf("%s: got %d", path, w.Code)
			}
		}
	}
}

func TestInvalidMoodAndResult(t *testing.T) {
	r := gin.New()
	h := handler{}
	r.POST("/jobs", h.enqueue)
	r.POST("/result", h.result)
	for path, body := range map[string]string{
		"/jobs":   `{"photoKey":"photo","mood":"custom prompt"}`,
		"/result": "not an image",
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, bytes.NewBufferString(body)))
		if w.Code != http.StatusBadRequest {
			t.Fatalf("%s: got %d", path, w.Code)
		}
	}
}

// Run against a migrated test database. Roll back fixtures and shadow the live queue.
func TestMoodQueue(t *testing.T) {
	url := os.Getenv("MOOD_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("MOOD_TEST_DATABASE_URL is not set")
	}
	ctx := t.Context()
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	exec := func(sql string) {
		t.Helper()
		if _, err := tx.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE TEMP TABLE mood_jobs (LIKE mood_jobs INCLUDING ALL);
		CREATE TEMP TABLE mood_worker (LIKE mood_worker INCLUDING ALL);
		INSERT INTO users (user_name, user_pass) VALUES ('mood-owner','-'),('mood-other','-');
		INSERT INTO sessions (user_id, token, expires_at) SELECT user_id, user_name, now()+interval '1 hour'
		FROM users WHERE user_name IN ('mood-owner','mood-other');
		WITH cat AS (INSERT INTO cats (user_id,name,birth_date,breed,weight,habits,description)
		SELECT user_id,user_name,current_date,'',1,'','' FROM users WHERE user_name IN ('mood-owner','mood-other')
		RETURNING user_id,cat_id,name)
		INSERT INTO files (user_id,cat_id,key,url,width,height,size,type)
		SELECT user_id,cat_id,name||'-photo','',1,1,1,'image/jpeg' FROM cat;`)
	r := gin.New()
	Register(r.Group(""), tx, "worker")
	call := func(method, path, token, lease, body string, want int) string {
		t.Helper()
		req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("X-Job-Lease", lease)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s: %d %s (want %d)", path, w.Code, w.Body.String(), want)
		}
		return w.Body.String()
	}
	status := func(state string, queued int) {
		t.Helper()
		want := fmt.Sprintf(`{"status":%q,"queuedCount":%d,"activeLimit":%d}`, state, queued, activeLimit)
		if got := call("GET", "/status", "", "", "", 200); got != want {
			t.Fatalf("status %s, want %s", got, want)
		}
	}
	claim := func(photoKey string) string {
		t.Helper()
		body := call("POST", "/worker/poll?ready=true", "worker", "", "", 200)
		var job db.ClaimMoodJobRow
		if json.Unmarshal([]byte(body), &job) != nil || job.Lease == "" || job.Mood != "happy" || job.PhotoKey != photoKey {
			t.Fatal(body)
		}
		return job.Lease
	}
	status("offline", 0)
	const request = `{"mood":"happy","photoKey":"mood-owner-photo"}`
	call("POST", "/jobs", "mood-other", "", request, 404)
	for range activeLimit - 1 {
		call("POST", "/jobs", "mood-owner", "", request, 202)
	}
	status("offline", activeLimit-1)
	call("POST", "/worker/poll", "worker", "", "", 204)
	status("gpu_unavailable", activeLimit-1)
	call("POST", "/jobs", "mood-owner", "", request, 202)
	status("gpu_unavailable", activeLimit)
	call("POST", "/jobs", "mood-owner", "", request, 409)
	stale := claim("mood-owner-photo")
	status("busy", activeLimit-1)
	call("POST", "/jobs", "mood-owner", "", request, 409)
	call("POST", "/jobs", "mood-other", "", `{"mood":"happy","photoKey":"mood-other-photo"}`, 202)
	status("busy", activeLimit)
	exec("UPDATE mood_worker SET seen_at=now()-interval '36 seconds'")
	status("offline", activeLimit)
	call("POST", "/worker/poll", "worker", stale, "", 204)
	status("busy", activeLimit)
	exec("UPDATE mood_jobs SET expires_at=now()-interval '1 second'")
	status("ready", activeLimit+1)
	current := claim("mood-owner-photo")
	call("POST", "/worker/fail", "worker", stale, "", 409)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4, 4)), nil); err != nil {
		t.Fatal(err)
	}
	call("POST", "/worker/result", "worker", current, buf.String(), 204)
	call("POST", "/worker/result", "worker", current, buf.String(), 409)
	status("ready", activeLimit)
	call("POST", "/jobs", "mood-owner", "", request, 202)
	for range activeLimit - 1 {
		call("POST", "/worker/fail", "worker", claim("mood-owner-photo"), "", 204)
	}
	call("POST", "/worker/fail", "worker", claim("mood-other-photo"), "", 204)
	call("POST", "/worker/fail", "worker", claim("mood-owner-photo"), "", 204)
	status("ready", 0)
	exec("UPDATE mood_worker SET seen_at=now()-interval '36 seconds'")
	status("offline", 0)
	var jobs []Job
	body := call("GET", "/jobs", "mood-owner", "", "", 200)
	if json.Unmarshal([]byte(body), &jobs) != nil || len(jobs) != activeLimit+1 || jobs[activeLimit].Status != "done" {
		t.Fatal(body)
	}
	path := fmt.Sprintf("/jobs/%d/image", jobs[activeLimit].ID)
	call("GET", path, "mood-other", "", "", 404)
	if got := call("GET", path, "mood-owner", "", "", 200); got != buf.String() {
		t.Fatal("wrong image")
	}

	call("POST", "/jobs", "mood-owner", "", request, 202)
	for range 3 {
		claim("mood-owner-photo")
		exec("UPDATE mood_jobs SET expires_at=now()-interval '1 second' WHERE status='running'")
	}
	status("ready", 0)
	call("POST", "/worker/poll?ready=true", "worker", "", "", 204)
	call("POST", "/jobs", "mood-owner", "", request, 202)
	claim("mood-owner-photo") // Hold this job open while newer jobs are pruned.
	for range 12 {
		call("POST", "/jobs", "mood-owner", "", request, 202)
		call("POST", "/worker/fail", "worker", claim("mood-owner-photo"), "", 204)
	}
	body = call("GET", "/jobs", "mood-owner", "", "", 200)
	if json.Unmarshal([]byte(body), &jobs) != nil || len(jobs) != 12 || jobs[11].Status != "running" {
		t.Fatal(body)
	}
	call("GET", path, "mood-owner", "", "", 404)
}
