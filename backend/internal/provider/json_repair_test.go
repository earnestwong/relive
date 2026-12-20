package provider

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestRepairJSON_TrailingComma(t *testing.T) {
	cases := []string{
		`{"description":"a","reason":"b",}`,
		"{\"description\":\"a\",\n  \"reason\":\"b\",\n}",
		`{"a":1,"b":[1,2,],}`,
	}
	for _, src := range cases {
		var v map[string]interface{}
		if err := unmarshalJSONLenient(src, &v); err != nil {
			t.Fatalf("expected repair to succeed for %q, got %v", src, err)
		}
	}
}

func TestRepairJSON_StrayQuoteBeforeBrace(t *testing.T) {
	src := `{"description":"a","reason":"b","}`
	var v map[string]interface{}
	if err := unmarshalJSONLenient(src, &v); err != nil {
		t.Fatalf("expected repair to succeed, got %v", err)
	}
	if v["reason"] != "b" {
		t.Errorf("unexpected reason: %v", v["reason"])
	}
}

func TestRepairJSON_CodeFence(t *testing.T) {
	src := "```json\n{\"description\":\"a\",\"reason\":\"b\",}\n```"
	var v map[string]interface{}
	if err := unmarshalJSONLenient(src, &v); err != nil {
		t.Fatalf("expected repair to succeed, got %v", err)
	}
}

func TestUnmarshalJSONLenient_ValidJSONUntouched(t *testing.T) {
	src := `{"description":"a, }","reason":"keep"}`
	var v map[string]interface{}
	if err := unmarshalJSONLenient(src, &v); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if v["description"] != "a, }" {
		t.Errorf("valid content was modified: %v", v["description"])
	}
}

func TestUnmarshalJSONLenient_InvalidReturnsError(t *testing.T) {
	var v map[string]interface{}
	if err := unmarshalJSONLenient(`{"a":`, &v); err == nil {
		t.Error("expected error for unrecoverable JSON")
	}
}

func TestVLLMProvider_Analyze_RetriesOnBrokenJSON(t *testing.T) {
	var calls int32
	brokenJSON := `{"description":"a","main_category":"风景","reason":"b",}`
	goodJSON := `{"description":"a","main_category":"风景","memory_score":70,"beauty_score":80,"tags":"x","reason":"b"}`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		content := goodJSON
		// 第一次返回完全无法修复的响应，第二次返回合法 JSON
		if atomic.LoadInt32(&calls) == 1 {
			content = brokenJSON[:len(brokenJSON)-2] // 去掉 `,}` 变成无法修复的残缺 JSON
		}
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"choices": []map[string]interface{}{
				{"message": map[string]interface{}{"content": content}},
			},
		})
	}))
	defer srv.Close()

	p, err := NewVLLMProvider(&VLLMConfig{Endpoint: srv.URL, Model: "m", Timeout: 10})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	result, err := p.Analyze(&AnalyzeRequest{ImageData: []byte("x"), ImagePath: "/t.jpg"})
	if err != nil {
		t.Fatalf("expected retry to recover, got %v", err)
	}
	if result.BeautyScore != 80 {
		t.Errorf("unexpected beauty score: %v", result.BeautyScore)
	}
	if got := atomic.LoadInt32(&calls); got != 2 {
		t.Errorf("expected 2 requests (initial + retry), got %d", got)
	}
}

func TestVLLMProvider_Analyze_RepairsWithoutRetry(t *testing.T) {
	var calls int32
	brokenJSON := `{"description":"a","main_category":"风景","memory_score":70,"beauty_score":80,"tags":"x","reason":"b",}`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.WriteHeader(http.StatusOK)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"choices": []map[string]interface{}{
				{"message": map[string]interface{}{"content": brokenJSON}},
			},
		})
	}))
	defer srv.Close()

	p, err := NewVLLMProvider(&VLLMConfig{Endpoint: srv.URL, Model: "m", Timeout: 10})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if _, err := p.Analyze(&AnalyzeRequest{ImageData: []byte("x"), ImagePath: "/t.jpg"}); err != nil {
		t.Fatalf("expected local repair to succeed, got %v", err)
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Errorf("expected 1 request (fixed locally), got %d", got)
	}
}
