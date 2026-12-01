package release

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
)

type scriptedCall struct {
	wantArgs string
	stdout   string
	err      error
	wantBody string
}

type concurrentRunner struct {
	mu     sync.Mutex
	assets []Asset
}

func (r *concurrentRunner) Run(stdin io.Reader, args ...string) ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	joined := strings.Join(args, " ")
	switch {
	case joined == "repos/acme/widgets":
		return []byte(`{"default_branch":"main","permissions":{"push":true}}`), nil
	case joined == "--paginate --slurp repos/acme/widgets/releases?per_page=100":
		return []byte(releasePages(releaseJSON(7, 1))), nil
	case joined == "--paginate --slurp repos/acme/widgets/releases/7/assets?per_page=100":
		return json.Marshal([][]Asset{r.assets})
	case strings.HasPrefix(joined, "--method POST -H Content-Type: image/png"):
		body, err := io.ReadAll(stdin)
		if err != nil {
			return nil, err
		}
		name := joined[strings.LastIndex(joined, "name=")+len("name="):]
		asset := Asset{
			Name:               name,
			State:              "uploaded",
			Size:               int64(len(body)),
			BrowserDownloadURL: expectedURL("acme", "widgets", Tag, name),
		}
		r.assets = append(r.assets, asset)
		return json.Marshal(asset)
	default:
		return nil, fmt.Errorf("unexpected call %q", joined)
	}
}

type scriptedRunner struct {
	t     *testing.T
	calls []scriptedCall
	seen  int
}

func (r *scriptedRunner) Run(stdin io.Reader, args ...string) ([]byte, error) {
	r.t.Helper()
	if r.seen >= len(r.calls) {
		r.t.Fatalf("unexpected gh api call: %q", args)
	}
	call := r.calls[r.seen]
	r.seen++
	if got := strings.Join(args, " "); got != call.wantArgs {
		r.t.Fatalf("call %d args = %q, want %q", r.seen, got, call.wantArgs)
	}
	if call.wantBody != "" {
		body, err := io.ReadAll(stdin)
		if err != nil {
			r.t.Fatal(err)
		}
		if string(body) != call.wantBody {
			r.t.Fatalf("call %d body = %q, want %q", r.seen, body, call.wantBody)
		}
	}
	return []byte(call.stdout), call.err
}

func releaseJSON(id, ordinal int) string {
	return fmt.Sprintf(`{"id":%d,"tag_name":%q,"name":%q,"draft":false,"prerelease":true}`, id, releaseTag(ordinal), releaseTitle(ordinal))
}

func releasePages(values ...string) string { return "[[" + strings.Join(values, ",") + "]]" }

func assetPages(count int) string {
	values := make([]string, count)
	for index := range count {
		values[index] = fmt.Sprintf(`{"name":"other-%04d.png","state":"uploaded","size":1}`, index)
	}
	return "[[" + strings.Join(values, ",") + "]]"
}

func repositoryCall() scriptedCall {
	return scriptedCall{wantArgs: "repos/acme/widgets", stdout: `{"default_branch":"main","permissions":{"push":true}}`}
}

func seriesCall(values ...string) scriptedCall {
	return scriptedCall{wantArgs: "--paginate --slurp repos/acme/widgets/releases?per_page=100", stdout: releasePages(values...)}
}

func assetsCall(id int, stdout string) scriptedCall {
	return scriptedCall{wantArgs: fmt.Sprintf("--paginate --slurp repos/acme/widgets/releases/%d/assets?per_page=100", id), stdout: stdout}
}

func TestCheckAccessRequiresPushAndManagedPrerelease(t *testing.T) {
	run := &scriptedRunner{t: t, calls: []scriptedCall{repositoryCall(), seriesCall(releaseJSON(7, 1), releaseJSON(8, 2))}}
	value, err := NewClient(run).CheckAccess("acme", "widgets")
	if err != nil {
		t.Fatal(err)
	}
	if value.ID != 8 || value.TagName != "gh-image-evidence-2" {
		t.Fatalf("value = %#v", value)
	}
}

func TestCheckAccessRejectsReadOnlyRepository(t *testing.T) {
	run := &scriptedRunner{t: t, calls: []scriptedCall{{wantArgs: "repos/acme/widgets", stdout: `{"default_branch":"main","permissions":{"push":false}}`}}}
	_, err := NewClient(run).CheckAccess("acme", "widgets")
	if err == nil || !strings.Contains(err.Error(), "push access") {
		t.Fatalf("error = %v, want push access failure", err)
	}
}

func TestCheckAccessRejectsGapInManagedSeries(t *testing.T) {
	run := &scriptedRunner{t: t, calls: []scriptedCall{repositoryCall(), seriesCall(releaseJSON(7, 1), releaseJSON(9, 3))}}
	_, err := NewClient(run).CheckAccess("acme", "widgets")
	if err == nil || !strings.Contains(err.Error(), "ordinal 3, expected 2") {
		t.Fatalf("error = %v, want gap failure", err)
	}
}

func TestCheckAccessRejectsMalformedManagedRelease(t *testing.T) {
	malformed := `{"id":8,"tag_name":"gh-image-evidence-2","name":"Unexpected title","draft":false,"prerelease":true}`
	run := &scriptedRunner{t: t, calls: []scriptedCall{repositoryCall(), seriesCall(releaseJSON(7, 1), malformed)}}
	_, err := NewClient(run).CheckAccess("acme", "widgets")
	if err == nil || !strings.Contains(err.Error(), `must be a published prerelease named "Automated screenshot evidence (2)"`) {
		t.Fatalf("error = %v, want metadata failure", err)
	}
}

func TestInitCreatesOneNonLatestPrerelease(t *testing.T) {
	run := &scriptedRunner{t: t, calls: []scriptedCall{
		{wantArgs: "repos/acme/widgets", stdout: `{"default_branch":"trunk","permissions":{"push":true}}`},
		{wantArgs: "repos/acme/widgets/releases/tags/gh-image-evidence", err: &APIError{Status: 404, ExitCode: 1, Message: "not found"}},
		{wantArgs: "--method POST repos/acme/widgets/releases --input -", wantBody: `{"body":"Stable storage for screenshots uploaded by the gh-image extension.","draft":false,"make_latest":"false","name":"Automated screenshot evidence","prerelease":true,"tag_name":"gh-image-evidence","target_commitish":"trunk"}` + "\n", stdout: `{"id":8,"tag_name":"gh-image-evidence","name":"Automated screenshot evidence","draft":false,"prerelease":true,"html_url":"https://github.com/acme/widgets/releases/tag/gh-image-evidence"}`},
	}}
	result, err := NewClient(run).Init("acme", "widgets")
	if err != nil {
		t.Fatal(err)
	}
	if !result.Created || result.Release.HTMLURL == "" {
		t.Fatalf("result = %#v", result)
	}
}

func TestUploadReusesMatchingAssetBeyondFirstPageAndRelease(t *testing.T) {
	digest := strings.Repeat("a", 64)
	name := digest + ".png"
	url := "https://github.com/acme/widgets/releases/download/gh-image-evidence-2/" + name
	pages := fmt.Sprintf(`[[{"name":"other.png","state":"uploaded","size":1}],[{"name":%q,"state":"uploaded","size":3,"browser_download_url":%q}]]`, name, url)
	run := &scriptedRunner{t: t, calls: []scriptedCall{repositoryCall(), seriesCall(releaseJSON(7, 1), releaseJSON(8, 2)), assetsCall(7, `[]`), assetsCall(8, pages)}}
	result, err := NewClient(run).Upload("acme", "widgets", digest, 3, bytes.NewBufferString("png"))
	if err != nil || result.URL != url || result.Uploaded {
		t.Fatalf("result = %#v, error = %v", result, err)
	}
}

func TestUploadCreatesContentAddressedAsset(t *testing.T) {
	digest := strings.Repeat("d", 64)
	name := digest + ".png"
	url := "https://github.com/acme/widgets/releases/download/gh-image-evidence/" + name
	run := &scriptedRunner{t: t, calls: []scriptedCall{
		repositoryCall(), seriesCall(releaseJSON(7, 1)), assetsCall(7, `[]`),
		{wantArgs: "--method POST -H Content-Type: image/png -H Content-Length: 3 --input - https://uploads.github.com/repos/acme/widgets/releases/7/assets?name=" + name, wantBody: "png", stdout: fmt.Sprintf(`{"name":%q,"state":"uploaded","size":3,"browser_download_url":%q}`, name, url)},
	}}
	result, err := NewClient(run).Upload("acme", "widgets", digest, 3, bytes.NewBufferString("png"))
	if err != nil || result.URL != url || !result.Uploaded {
		t.Fatalf("result = %#v, error = %v", result, err)
	}
}

func TestConcurrentDifferentDigestsRemainDistinct(t *testing.T) {
	run := &concurrentRunner{}
	digests := []string{strings.Repeat("1", 64), strings.Repeat("2", 64)}
	results := make([]UploadResult, len(digests))
	errors := make([]error, len(digests))
	start := make(chan struct{})
	var workers sync.WaitGroup
	for index, digest := range digests {
		workers.Add(1)
		go func(index int, digest string) {
			defer workers.Done()
			<-start
			results[index], errors[index] = NewClient(run).Upload("acme", "widgets", digest, 3, bytes.NewBufferString("png"))
		}(index, digest)
	}
	close(start)
	workers.Wait()
	for index, err := range errors {
		if err != nil {
			t.Fatalf("upload %d: %v", index, err)
		}
	}
	if results[0].URL == results[1].URL || !results[0].Uploaded || !results[1].Uploaded {
		t.Fatalf("results = %#v", results)
	}
	run.mu.Lock()
	defer run.mu.Unlock()
	if len(run.assets) != 2 || run.assets[0].Name == run.assets[1].Name {
		t.Fatalf("assets = %#v", run.assets)
	}
}

func TestUploadWaitsForConcurrentAssetAfterDuplicate(t *testing.T) {
	digest := strings.Repeat("b", 64)
	name := digest + ".png"
	url := "https://github.com/acme/widgets/releases/download/gh-image-evidence/" + name
	run := &scriptedRunner{t: t, calls: []scriptedCall{
		repositoryCall(), seriesCall(releaseJSON(7, 1)), assetsCall(7, `[]`),
		{wantArgs: "--method POST -H Content-Type: image/png -H Content-Length: 3 --input - https://uploads.github.com/repos/acme/widgets/releases/7/assets?name=" + name, wantBody: "png", err: &APIError{Status: 422, ExitCode: 1, Message: "already exists"}},
		assetsCall(7, fmt.Sprintf(`[[{"name":%q,"state":"starter","size":0}]]`, name)),
		assetsCall(7, fmt.Sprintf(`[[{"name":%q,"state":"uploaded","size":3,"browser_download_url":%q}]]`, name, url)),
	}}
	c := NewClient(run)
	c.sleep = func(time.Duration) {}
	result, err := c.Upload("acme", "widgets", digest, 3, bytes.NewBufferString("png"))
	if err != nil || result.URL != url || result.Uploaded {
		t.Fatalf("result = %#v, error = %v", result, err)
	}
}

func TestUploadCreatesNextReleaseAtCapacity(t *testing.T) {
	digest := strings.Repeat("f", 64)
	name := digest + ".png"
	url := "https://github.com/acme/widgets/releases/download/gh-image-evidence-2/" + name
	full := assetPages(maxAssetsPerRelease)
	createBody := `{"body":"Stable storage for screenshots uploaded by the gh-image extension.","draft":false,"make_latest":"false","name":"Automated screenshot evidence (2)","prerelease":true,"tag_name":"gh-image-evidence-2","target_commitish":"main"}` + "\n"
	run := &scriptedRunner{t: t, calls: []scriptedCall{
		repositoryCall(), seriesCall(releaseJSON(7, 1)), assetsCall(7, full),
		{wantArgs: "--method POST repos/acme/widgets/releases --input -", wantBody: createBody, stdout: releaseJSON(8, 2)},
		assetsCall(7, full), assetsCall(8, `[]`),
		{wantArgs: "--method POST -H Content-Type: image/png -H Content-Length: 3 --input - https://uploads.github.com/repos/acme/widgets/releases/8/assets?name=" + name, wantBody: "png", stdout: fmt.Sprintf(`{"name":%q,"state":"uploaded","size":3,"browser_download_url":%q}`, name, url)},
	}}
	result, err := NewClient(run).Upload("acme", "widgets", digest, 3, bytes.NewBufferString("png"))
	if err != nil || result.URL != url || !result.Uploaded {
		t.Fatalf("result = %#v, error = %v", result, err)
	}
}

func TestUploadConvergesWhenAnotherClientCreatesNextRelease(t *testing.T) {
	digest := strings.Repeat("9", 64)
	name := digest + ".png"
	url := "https://github.com/acme/widgets/releases/download/gh-image-evidence-2/" + name
	full := assetPages(maxAssetsPerRelease)
	run := &scriptedRunner{t: t, calls: []scriptedCall{
		repositoryCall(), seriesCall(releaseJSON(7, 1)), assetsCall(7, full),
		{wantArgs: "--method POST repos/acme/widgets/releases --input -", err: &APIError{Status: 422, ExitCode: 1, Message: "already exists"}},
		{wantArgs: "repos/acme/widgets/releases/tags/gh-image-evidence-2", stdout: releaseJSON(8, 2)},
		assetsCall(7, full), assetsCall(8, `[]`),
		{wantArgs: "--method POST -H Content-Type: image/png -H Content-Length: 3 --input - https://uploads.github.com/repos/acme/widgets/releases/8/assets?name=" + name, wantBody: "png", stdout: fmt.Sprintf(`{"name":%q,"state":"uploaded","size":3,"browser_download_url":%q}`, name, url)},
	}}
	result, err := NewClient(run).Upload("acme", "widgets", digest, 3, bytes.NewBufferString("png"))
	if err != nil || result.URL != url {
		t.Fatalf("result = %#v, error = %v", result, err)
	}
}

func TestUploadMovesAfterConcurrentDifferentAssetFillsLastSlot(t *testing.T) {
	digest := strings.Repeat("8", 64)
	name := digest + ".png"
	url := "https://github.com/acme/widgets/releases/download/gh-image-evidence-2/" + name
	almostFull, full := assetPages(maxAssetsPerRelease-1), assetPages(maxAssetsPerRelease)
	run := &scriptedRunner{t: t, calls: []scriptedCall{
		repositoryCall(), seriesCall(releaseJSON(7, 1)), assetsCall(7, almostFull),
		{wantArgs: "--method POST -H Content-Type: image/png -H Content-Length: 3 --input - https://uploads.github.com/repos/acme/widgets/releases/7/assets?name=" + name, wantBody: "png", err: &APIError{Status: 422, ExitCode: 1, Message: "release has reached the maximum number of assets"}},
		assetsCall(7, full), seriesCall(releaseJSON(7, 1)), assetsCall(7, full),
		{wantArgs: "--method POST repos/acme/widgets/releases --input -", stdout: releaseJSON(8, 2)},
		assetsCall(7, full), assetsCall(8, `[]`),
		{wantArgs: "--method POST -H Content-Type: image/png -H Content-Length: 3 --input - https://uploads.github.com/repos/acme/widgets/releases/8/assets?name=" + name, wantBody: "png", stdout: fmt.Sprintf(`{"name":%q,"state":"uploaded","size":3,"browser_download_url":%q}`, name, url)},
	}}
	result, err := NewClient(run).Upload("acme", "widgets", digest, 3, bytes.NewBufferString("png"))
	if err != nil || result.URL != url {
		t.Fatalf("result = %#v, error = %v", result, err)
	}
}

func TestUploadStopsWhenPendingAssetNeverCompletes(t *testing.T) {
	digest := strings.Repeat("e", 64)
	name := digest + ".png"
	pending := fmt.Sprintf(`[[{"name":%q,"state":"starter","size":0}]]`, name)
	calls := []scriptedCall{repositoryCall(), seriesCall(releaseJSON(7, 1)), assetsCall(7, pending)}
	for range 3 {
		calls = append(calls, assetsCall(7, pending))
	}
	run := &scriptedRunner{t: t, calls: calls}
	c := NewClient(run)
	c.attempts = 3
	c.sleep = func(time.Duration) {}
	_, err := c.Upload("acme", "widgets", digest, 3, bytes.NewBufferString("png"))
	if err == nil || !strings.Contains(err.Error(), "remained in state") || !strings.Contains(err.Error(), "refusing to delete or replace") {
		t.Fatalf("error = %v", err)
	}
}

func TestUploadRefusesSameNameWithDifferentSizeAcrossSeries(t *testing.T) {
	digest := strings.Repeat("c", 64)
	name := digest + ".png"
	run := &scriptedRunner{t: t, calls: []scriptedCall{
		repositoryCall(), seriesCall(releaseJSON(7, 1), releaseJSON(8, 2)), assetsCall(7, `[]`),
		assetsCall(8, fmt.Sprintf(`[[{"name":%q,"state":"uploaded","size":4}]]`, name)),
	}}
	_, err := NewClient(run).Upload("acme", "widgets", digest, 3, bytes.NewBufferString("png"))
	if err == nil || !strings.Contains(err.Error(), "size") {
		t.Fatalf("error = %v, want size mismatch", err)
	}
}

func TestUploadRejectsInvalidInputBeforeGitHubCall(t *testing.T) {
	for _, test := range []struct {
		name   string
		digest string
		size   int64
		body   string
	}{
		{name: "digest", digest: "ABC", size: 3, body: "png"},
		{name: "size", digest: strings.Repeat("a", 64), size: 4, body: "png"},
	} {
		t.Run(test.name, func(t *testing.T) {
			run := &scriptedRunner{t: t}
			_, err := NewClient(run).Upload("acme", "widgets", test.digest, test.size, bytes.NewBufferString(test.body))
			if err == nil || run.seen != 0 {
				t.Fatalf("error = %v, calls = %d", err, run.seen)
			}
		})
	}
}
