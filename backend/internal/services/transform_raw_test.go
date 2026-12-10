package services

import (
	"encoding/json"
	"testing"
)

func TestTransformRawJSONMatchesTransformDocument(t *testing.T) {
	raw := []byte(`{"_id":{"$oid":"507f1f77bcf86cd799439011"},"mobile":" 9876543210 ","name":" John Doe ","fname":" Father Name ","address":" 123 Main!St ","alt":" 9123456789 ","id":" ID123 ","email":" a@b.com "}`)

	var m map[string]interface{}
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("unmarshal map: %v", err)
	}

	svc1 := &OpenSearchService{}
	svc2 := &OpenSearchService{}

	gotMap := svc1.TransformDocument(m)
	gotRaw, err := svc2.TransformRawJSON(raw)
	if err != nil {
		t.Fatalf("TransformRawJSON error: %v", err)
	}

	if gotMap != gotRaw {
		t.Fatalf("mismatch:\n map=%+v\n raw=%+v", gotMap, gotRaw)
	}
	if generateDocumentID(gotMap) != generateDocumentID(gotRaw) {
		t.Fatalf("doc ID mismatch: %s vs %s", generateDocumentID(gotMap), generateDocumentID(gotRaw))
	}
}

func TestBuildFieldQueryPhoneOptimization(t *testing.T) {
	// Full 10-digit phone -> single exact term clause (no prefix, no padded variants)
	qFull := buildFieldQuery("mobile", " 9876543210 ")
	termMap, ok := qFull["term"].(map[string]interface{})
	if !ok || termMap["mobile"] != "9876543210" {
		t.Fatalf("expected single exact term for 10-digit mobile, got %#v", qFull)
	}

	// Partial <10-digit phone -> bool.should with exact term + prefix
	qPartial := buildFieldQuery("alt", "98765")
	boolMap, ok := qPartial["bool"].(map[string]interface{})
	if !ok {
		t.Fatalf("expected bool query for partial phone, got %#v", qPartial)
	}
	should, ok := boolMap["should"].([]map[string]interface{})
	if !ok || len(should) != 2 {
		t.Fatalf("expected 2 should clauses (term + prefix) for partial phone, got %#v", boolMap["should"])
	}
}

