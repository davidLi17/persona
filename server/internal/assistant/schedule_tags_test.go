package assistant

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestTaskTagsNormalization(t *testing.T) {
	for _, tc := range []struct {
		name     string
		in, want []string
		invalid  bool
	}{
		{"missing", nil, []string{}, false},
		{"trim and deduplicate", []string{" work ", "", "巡检", "work", "Work", "  "}, []string{"work", "巡检", "Work"}, false},
		{"unicode boundary", []string{strings.Repeat("巡", 64)}, []string{strings.Repeat("巡", 64)}, false},
		{"too long", []string{strings.Repeat("巡", 65)}, nil, true},
		{"too many", strings.Fields("a b c d e f g h i j k l m n o p q"), nil, true},
		{"count after normalization", strings.Fields("a b c d e f g h i j k l m n o p p p"), strings.Fields("a b c d e f g h i j k l m n o p"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := normalizeTaskTags(tc.in)
			if (err != nil) != tc.invalid || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v, %v; want %v (invalid %v)", got, err, tc.want, tc.invalid)
			}
		})
	}
}

func TestTaskTagsSparseEdit(t *testing.T) {
	old := Task{Title: "Daily", Prompt: "Summarize", Repeat: repeatDaily, Time: "09:00", Tags: []string{"work"}}
	for _, tc := range []struct {
		body string
		want []string
	}{
		{`{"title":"Changed"}`, []string{"work"}},
		{`{"tags":[]}`, []string{}},
		{`{"tags":null}`, []string{}},
		{`{"tags":[" news ","news"]}`, []string{"news"}},
	} {
		var raw map[string]json.RawMessage
		if err := json.Unmarshal([]byte(tc.body), &raw); err != nil {
			t.Fatal(err)
		}
		in, err := decodeTaskEdit(raw, old)
		if err != nil {
			t.Fatal(err)
		}
		updated := editTask(old, in, time.Unix(1800000000, 0))
		if err := checkTask(&updated, time.Unix(1800000000, 0)); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(updated.Tags, tc.want) {
			t.Fatalf("%s: got %v", tc.body, updated.Tags)
		}
		if old.Tags[0] != "work" {
			t.Fatal("edit mutated stored tags")
		}
	}
}

func TestTaskTagsRoutes(t *testing.T) {
	st := &memStore{}
	tasks := []Task{
		{ID: "tagged", Title: "Tagged", Prompt: "Summarize", Repeat: repeatDaily, Time: "09:00", Tags: []string{"work"}},
		{ID: "legacy", Title: "Legacy", Prompt: "Summarize", Repeat: repeatDaily, Time: "09:00"},
	}
	if err := st.PutSetting(t.Context(), tasksKey, tasks); err != nil {
		t.Fatal(err)
	}
	c := newServiceOn(t, newFakeHub(), st)
	for _, tc := range []struct {
		query string
		count int
	}{{"", 2}, {"?tag=work", 1}, {"?tag=missing", 0}, {"?tag=%20work%20", 1}, {"?tag=Work", 0}} {
		response := httptest.NewRecorder()
		c.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/assistant/tasks"+tc.query, nil))
		if response.Code != http.StatusOK {
			t.Fatalf("%s: %s", tc.query, response.Body.String())
		}
		var body struct {
			Tasks []Task `json:"tasks"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if len(body.Tasks) != tc.count {
			t.Fatalf("%s: %s", tc.query, response.Body.String())
		}
		for _, task := range body.Tasks {
			if task.Tags == nil {
				t.Fatal("legacy tags must be an empty array")
			}
		}
	}
	request := httptest.NewRequest(http.MethodPut, "/api/v1/assistant/tasks/tagged", strings.NewReader(`{"tags":[" updated ","updated"]}`))
	request.SetPathValue("id", "tagged")
	response := httptest.NewRecorder()
	c.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("edit: %s", response.Body.String())
	}

	for _, tc := range []struct {
		method, body string
		status       int
	}{
		{http.MethodPatch, `{"tags":[]}`, http.StatusOK},
		{http.MethodPut, `{"tags":"invalid"}`, http.StatusBadRequest},
		{http.MethodPut, `{"tags":["` + strings.Repeat("x", 65) + `"]}`, http.StatusBadRequest},
		{http.MethodPut, `{"tags":["updated"]}`, http.StatusOK},
		{http.MethodPut, `{"title":"Metadata edit"}`, http.StatusOK},
	} {
		req := httptest.NewRequest(tc.method, "/api/v1/assistant/tasks/tagged", strings.NewReader(tc.body))
		req.SetPathValue("id", "tagged")
		res := httptest.NewRecorder()
		c.ServeHTTP(res, req)
		if res.Code != tc.status {
			t.Fatalf("%s %s: %d %s", tc.method, tc.body, res.Code, res.Body.String())
		}
	}
	create := httptest.NewRecorder()
	c.ServeHTTP(create, httptest.NewRequest(http.MethodPost, "/api/v1/assistant/tasks", strings.NewReader(`{"title":"New task","prompt":"Summarize","repeat":"daily","time":"09:00","tags":[" new ","new"]}`)))
	if create.Code != http.StatusOK {
		t.Fatalf("create: %d %s", create.Code, create.Body.String())
	}
	var created struct {
		Task Task `json:"task"`
	}
	if err := json.Unmarshal(create.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(created.Task.Tags, []string{"new"}) {
		t.Fatalf("created tags %v", created.Task.Tags)
	}
	var stored []Task
	if _, err := st.Setting(t.Context(), tasksKey, &stored); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(stored[0].Tags, []string{"updated"}) {
		t.Fatalf("stored tags %v", stored[0].Tags)
	}
}

func TestTaskTagsDefinition(t *testing.T) {
	old := Task{Title: "Daily"}
	if !sameTaskDefinition(old, Task{Title: "Daily", Tags: []string{}}) {
		t.Fatal("empty tags changed legacy definition")
	}
	if sameTaskDefinition(old, Task{Title: "Daily", Tags: []string{"work"}}) {
		t.Fatal("tag-only edit ignored by no-op or stale-edit checks")
	}
}

// A task saved before tags has no tags field. Renaming or pausing it with selected content does not change its run
// settings: the edit succeeds from every client, and nothing asks its computer to check the selections again (#29333).
func TestTaskTagsMissingKeepsSelectedTaskEditsLocal(t *testing.T) {
	const prompt = `<persona-context kind="skill" ref="review">Review</persona-context>` + "\n\nReview notes"
	saved := `[{"id":"job","title":"Review","prompt":` + strconv.Quote(prompt) + `,"prompt_selections":true,` +
		`"repeat":"daily","time":"12:00","weekdays":[1,3],"enabled":true,"machine_id":"box","session_id":"source"}]`
	legacy := `{"routines":[{"id":"job","title":"Renamed","prompt":` + strconv.Quote(prompt) + `,"time":"12:00","weekdays":[1,3],"enabled":false}]}`
	for _, tc := range []struct {
		name, route, path, body, title string
		enabled                        bool
	}{
		{"rename", "PUT /api/v1/assistant/tasks/{id}", "/api/v1/assistant/tasks/job", `{"title":"Renamed"}`, "Renamed", true},
		{"pause", "PATCH /api/v1/assistant/tasks/{id}", "/api/v1/assistant/tasks/job", `{"enabled":false}`, "Review", false},
		{"legacy routines client", "PUT /api/v1/assistant/routines", "/api/v1/assistant/routines", legacy, "Renamed", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := &memStore{}
			st.setRawSetting(tasksKey, []byte(saved))
			c := newServiceOn(t, newFakeHub(), st)
			method, _, _ := strings.Cut(tc.route, " ")
			req := httptest.NewRequest(method, tc.path, strings.NewReader(tc.body))
			req.SetPathValue("id", "job")
			res := httptest.NewRecorder()
			c.ServeHTTP(res, req)
			var stored []Task
			if _, err := st.Setting(t.Context(), tasksKey, &stored); err != nil {
				t.Fatal(err)
			}
			if res.Code != http.StatusOK || len(stored) != 1 {
				t.Fatalf("edit: %d %s; stored %+v", res.Code, res.Body.String(), stored)
			}
			got := stored[0]
			if got.Title != tc.title || got.Enabled != tc.enabled || got.Prompt != prompt || !got.PromptSelections ||
				got.MachineID != "box" || got.SessionID != "source" || len(got.Tags) != 0 {
				t.Fatalf("edit changed the task's selections, source or tags: %+v", got)
			}
		})
	}
}
