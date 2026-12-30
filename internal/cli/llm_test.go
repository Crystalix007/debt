package cli_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Crystalix007/debt/internal/llm"
	"github.com/Crystalix007/debt/internal/model"
)

func clearCLIEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{
		llm.EnvBaseURL, llm.EnvAPIKey, llm.EnvModel, llm.EnvTimeout, llm.EnvCacheDir,
	} {
		t.Setenv(k, "")
	}
}

func setCLIEnv(t *testing.T, baseURL, cacheDir string) {
	t.Helper()
	t.Setenv(llm.EnvBaseURL, baseURL)
	t.Setenv(llm.EnvAPIKey, "test-key-secret")
	t.Setenv(llm.EnvModel, "mock-model")
	t.Setenv(llm.EnvTimeout, "5s")
	t.Setenv(llm.EnvCacheDir, cacheDir)
}

func mockCLIServer(t *testing.T, content string, calls *atomic.Int32, status int) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls != nil {
			calls.Add(1)
		}
		if status != 0 && status != http.StatusOK {
			http.Error(w, "endpoint failure", status)
			return
		}
		if r.Header.Get("Authorization") != "Bearer test-key-secret" {
			http.Error(w, "bad auth", http.StatusUnauthorized)
			return
		}
		resp := map[string]any{
			"choices": []map[string]any{
				{"message": map[string]any{"role": "assistant", "content": content}},
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
}

func axisFingerprint(rep model.Report) map[string]model.AxisSummary {
	out := make(map[string]model.AxisSummary, len(rep.Axes))
	for _, a := range rep.Axes {
		out[a.Axis] = a
	}
	return out
}

func TestScanLLMAdvisoryCacheReplayAndDeterministicCore(t *testing.T) {
	clearCLIEnv(t)
	r, _, _ := cliFixture(t)
	cacheDir := t.TempDir()

	// Deterministic baseline scan without LLM.
	baseOut, errOut, code := run(t, "scan", r.Dir, "--format", "json")
	require.Equal(t, 0, code, "stderr: %s", errOut)
	var baseRep model.Report
	require.NoError(t, json.Unmarshal([]byte(baseOut), &baseRep))
	baseAxes := axisFingerprint(baseRep)
	assert.Nil(t, baseRep.LLM)

	content := `{"abstain":false,"observations":[{"unit_id":"file:internal/svc/svc.go","axis":"comprehension","subdimension":"llm_rubric","claim":"Handler has deeply nested loops","severity":0.42,"confidence":0.8,"citations":[{"path":"internal/svc/svc.go","line":1}]}]}`
	var calls atomic.Int32
	srv := mockCLIServer(t, content, &calls, http.StatusOK)
	setCLIEnv(t, srv.URL+"/v1", cacheDir)

	out1, errOut, code := run(t, "scan", r.Dir, "--format", "json", "--llm", "--llm-cache", cacheDir)
	require.Equal(t, 0, code, "stderr: %s", errOut)
	assert.Empty(t, errOut)
	assert.Equal(t, int32(1), calls.Load())

	var rep model.Report
	require.NoError(t, json.Unmarshal([]byte(out1), &rep))
	require.NotNil(t, rep.LLM)
	assert.True(t, rep.LLM.Enabled)
	assert.True(t, rep.LLM.Available)
	assert.Equal(t, "mock-model", rep.LLM.Model)
	assert.Equal(t, llm.PromptVersion, rep.LLM.PromptVersion)
	assert.Equal(t, llm.SchemaVersion, rep.LLM.SchemaVersion)
	assert.NotEmpty(t, rep.LLM.PromptHash)
	assert.NotEmpty(t, rep.LLM.InputHash)
	assert.Equal(t, 1, rep.LLM.AdvisoryObservations)
	assert.Equal(t, 0, rep.LLM.Unverified)

	var llmObs *model.Observation
	for i := range rep.Observations {
		if rep.Observations[i].Method == model.MethodLLM {
			llmObs = &rep.Observations[i]
		}
	}
	require.NotNil(t, llmObs)
	assert.Equal(t, model.DeterminismSampled, llmObs.Determinism)
	assert.Equal(t, model.StatusMeasured, llmObs.Status)
	assert.Equal(t, model.AxisComprehension, llmObs.Axis)
	assert.Equal(t, "file:internal/svc/svc.go", llmObs.UnitID)
	assert.Contains(t, llmObs.Evidence, "internal/svc/svc.go:1")
	require.NotNil(t, llmObs.LLM)
	assert.Equal(t, "mock-model", llmObs.LLM.Model)
	assert.Equal(t, rep.LLM.PromptHash, llmObs.LLM.PromptHash)
	assert.Equal(t, rep.LLM.InputHash, llmObs.LLM.InputHash)
	assert.NotContains(t, out1, "test-key-secret")

	// Deterministic core axes are unchanged by advisory LLM observations.
	curAxes := axisFingerprint(rep)
	for axis, base := range baseAxes {
		cur, ok := curAxes[axis]
		require.True(t, ok, "axis %s missing", axis)
		assert.Equal(t, base.Status, cur.Status, axis)
		assert.Equal(t, base.Density, cur.Density, axis)
		assert.Equal(t, base.Mass, cur.Mass, axis)
		assert.Equal(t, base.Systemic, cur.Systemic, axis)
		assert.Equal(t, base.Coverage, cur.Coverage, axis)
		assert.Equal(t, base.Confidence, cur.Confidence, axis)
		assert.Equal(t, base.ObservationCount, cur.ObservationCount, axis)
		assert.Equal(t, base.SignalIDs, cur.SignalIDs, axis)
	}
	require.NoError(t, model.ValidateReport(rep))

	// Replay from cache after the endpoint is gone: no new call, identical JSON.
	srv.Close()
	out2, errOut, code := run(t, "scan", r.Dir, "--format", "json", "--llm", "--llm-cache", cacheDir)
	require.Equal(t, 0, code, "stderr: %s", errOut)
	assert.Equal(t, int32(1), calls.Load())
	assert.Equal(t, out1, out2, "cached LLM scan must be byte-identical")
}

func TestScanLLMWithoutEnvFailsCleanly(t *testing.T) {
	clearCLIEnv(t)
	r, _, _ := cliFixture(t)

	stdout, stderr, code := run(t, "scan", r.Dir, "--format", "json", "--llm")
	assert.NotEqual(t, 0, code)
	assert.Empty(t, stdout)
	assert.Contains(t, stderr, "missing required environment variables")
	assert.Contains(t, stderr, llm.EnvBaseURL)
	assert.Contains(t, stderr, llm.EnvAPIKey)
	assert.Contains(t, stderr, llm.EnvModel)

	// Partial configuration still fails cleanly and names only missing variables.
	t.Setenv(llm.EnvBaseURL, "http://127.0.0.1:1/v1")
	t.Setenv(llm.EnvModel, "mock-model")
	stdout, stderr, code = run(t, "scan", r.Dir, "--format", "json", "--llm")
	assert.NotEqual(t, 0, code)
	assert.Empty(t, stdout)
	assert.Contains(t, stderr, llm.EnvAPIKey)
	assert.NotContains(t, stderr, "mock-model")
}

func TestScanLLMInvalidCitationsAndStrictResponse(t *testing.T) {
	clearCLIEnv(t)
	r, _, _ := cliFixture(t)

	baseOut, errOut, code := run(t, "scan", r.Dir, "--format", "json")
	require.Equal(t, 0, code, "stderr: %s", errOut)
	var baseRep model.Report
	require.NoError(t, json.Unmarshal([]byte(baseOut), &baseRep))

	content := `{"abstain":false,"observations":[
		{"unit_id":"file:internal/svc/svc.go","axis":"comprehension","claim":"uncited claim","severity":0.3,"confidence":0.6,"citations":[]},
		{"unit_id":"file:internal/svc/svc.go","axis":"correctness","claim":"bad citation","severity":0.3,"confidence":0.6,"citations":[{"path":"nope.go","line":1}]}
	]}`
	var calls atomic.Int32
	srv := mockCLIServer(t, content, &calls, http.StatusOK)
	defer srv.Close()
	setCLIEnv(t, srv.URL+"/v1", t.TempDir())

	out, errOut, code := run(t, "scan", r.Dir, "--format", "json", "--llm")
	require.Equal(t, 0, code, "stderr: %s", errOut)
	var rep model.Report
	require.NoError(t, json.Unmarshal([]byte(out), &rep))
	require.NotNil(t, rep.LLM)
	assert.Equal(t, 0, rep.LLM.AdvisoryObservations)
	assert.Equal(t, 2, rep.LLM.Unverified)
	assert.NotEmpty(t, rep.Unknowns)
	for _, o := range rep.Observations {
		if o.Method == model.MethodLLM {
			assert.Equal(t, model.StatusUnknown, o.Status)
			assert.NotEmpty(t, o.Reason)
		}
	}
	curAxes := axisFingerprint(rep)
	for axis, base := range axisFingerprint(baseRep) {
		cur := curAxes[axis]
		assert.Equal(t, base.Density, cur.Density, axis)
		assert.Equal(t, base.Mass, cur.Mass, axis)
	}

	// Strict schema parsing rejects unknown fields rather than accepting them.
	badSrv := mockCLIServer(t, `{"abstain":false,"observations":[],"unexpected":true}`, nil, http.StatusOK)
	defer badSrv.Close()
	setCLIEnv(t, badSrv.URL+"/v1", t.TempDir())
	stdout, stderr, code := run(t, "scan", r.Dir, "--format", "json", "--llm")
	assert.NotEqual(t, 0, code)
	assert.Empty(t, stdout)
	assert.Contains(t, stderr, "invalid LLM JSON response")

	// HTTP failure on a cache miss fails cleanly without leaking the key.
	errSrv := mockCLIServer(t, "", nil, http.StatusInternalServerError)
	defer errSrv.Close()
	setCLIEnv(t, errSrv.URL+"/v1", t.TempDir())
	stdout, stderr, code = run(t, "scan", r.Dir, "--format", "json", "--llm")
	assert.NotEqual(t, 0, code)
	assert.Empty(t, stdout)
	assert.Contains(t, stderr, "HTTP 500")
	assert.NotContains(t, stderr, "test-key-secret")
	assert.False(t, strings.Contains(stderr, "Bearer"))
}
