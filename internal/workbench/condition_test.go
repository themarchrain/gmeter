package workbench

import "testing"

func TestBusinessConditionClassifies(t *testing.T) {
	off := (*BusinessCondition)(nil)
	codeOK := &BusinessCondition{Field: "code", Value: "OK"}

	tests := []struct {
		name         string
		input        ClassifyInput
		wantCategory AttemptCategory
		wantReason   ConditionReason
	}{
		{
			name:         "condition off",
			input:        ClassifyInput{StatusCode: 200, Body: []byte(`{"code":"FAIL"}`), Condition: off},
			wantCategory: CategorySuccess,
		},
		{
			name:         "condition satisfied",
			input:        ClassifyInput{StatusCode: 200, Body: []byte(`{"code":"OK"}`), Condition: codeOK},
			wantCategory: CategorySuccess,
		},
		{
			name:         "field missing",
			input:        ClassifyInput{StatusCode: 200, Body: []byte(`{"other":1}`), Condition: codeOK},
			wantCategory: CategoryBusinessFailure,
			wantReason:   ReasonFieldMissing,
		},
		{
			name:         "value mismatch",
			input:        ClassifyInput{StatusCode: 200, Body: []byte(`{"code":"NO"}`), Condition: codeOK},
			wantCategory: CategoryBusinessFailure,
			wantReason:   ReasonValueMismatch,
		},
		{
			name:         "actual null versus string",
			input:        ClassifyInput{StatusCode: 200, Body: []byte(`{"code":null}`), Condition: codeOK},
			wantCategory: CategoryBusinessFailure,
			wantReason:   ReasonValueMismatch,
		},
		{
			name:         "actual null versus null",
			input:        ClassifyInput{StatusCode: 200, Body: []byte(`{"code":null}`), Condition: &BusinessCondition{Field: "code", Value: nil}},
			wantCategory: CategorySuccess,
		},
		{
			name:         "missing field versus null",
			input:        ClassifyInput{StatusCode: 200, Body: []byte(`{}`), Condition: &BusinessCondition{Field: "code", Value: nil}},
			wantCategory: CategoryBusinessFailure,
			wantReason:   ReasonFieldMissing,
		},
		{
			name:         "numeric equality",
			input:        ClassifyInput{StatusCode: 200, Body: []byte(`{"count":1}`), Condition: &BusinessCondition{Field: "count", Value: 1}},
			wantCategory: CategorySuccess,
		},
		{
			name:         "numeric value versus string",
			input:        ClassifyInput{StatusCode: 200, Body: []byte(`{"count":"1"}`), Condition: &BusinessCondition{Field: "count", Value: 1}},
			wantCategory: CategoryBusinessFailure,
			wantReason:   ReasonValueMismatch,
		},
		{
			name:         "string value versus numeric",
			input:        ClassifyInput{StatusCode: 200, Body: []byte(`{"count":1}`), Condition: &BusinessCondition{Field: "count", Value: "1"}},
			wantCategory: CategoryBusinessFailure,
			wantReason:   ReasonValueMismatch,
		},
		{
			name:         "boolean equality",
			input:        ClassifyInput{StatusCode: 200, Body: []byte(`{"active":true}`), Condition: &BusinessCondition{Field: "active", Value: true}},
			wantCategory: CategorySuccess,
		},
		{
			name:         "invalid json",
			input:        ClassifyInput{StatusCode: 200, Body: []byte(`not json`), Condition: codeOK},
			wantCategory: CategoryBusinessFailure,
			wantReason:   ReasonInvalidJSON,
		},
		{
			name:         "top level array",
			input:        ClassifyInput{StatusCode: 200, Body: []byte(`[{"code":"OK"}]`), Condition: codeOK},
			wantCategory: CategoryBusinessFailure,
			wantReason:   ReasonNotJSONObject,
		},
		{
			name:         "body beyond condition limit",
			input:        ClassifyInput{StatusCode: 200, Body: []byte(`{"code":"OK"}`), BodyTruncated: true, Condition: codeOK},
			wantCategory: CategoryBusinessFailure,
			wantReason:   ReasonBodyTooLarge,
		},
		{
			name:         "http failure wins over condition",
			input:        ClassifyInput{StatusCode: 500, Body: []byte(`{"code":"OK"}`), Condition: codeOK},
			wantCategory: CategoryHTTPFailure,
			wantReason:   ReasonHTTPStatus,
		},
		{
			name:         "transport failure wins over http",
			input:        ClassifyInput{TransportFailed: true, StatusCode: 500, Body: []byte(`{}`), Condition: codeOK},
			wantCategory: CategoryTransportFailure,
			wantReason:   ReasonTransport,
		},
		{
			name:         "http 299 is success",
			input:        ClassifyInput{StatusCode: 299, Body: []byte(`{}`)},
			wantCategory: CategorySuccess,
		},
		{
			name:         "http 300 is failure",
			input:        ClassifyInput{StatusCode: 300, Body: []byte(`{}`)},
			wantCategory: CategoryHTTPFailure,
			wantReason:   ReasonHTTPStatus,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := ClassifyAttempt(tt.input)
			if result.Category != tt.wantCategory {
				t.Errorf("Category = %q, want %q", result.Category, tt.wantCategory)
			}
			if result.Reason != tt.wantReason {
				t.Errorf("Reason = %q, want %q", result.Reason, tt.wantReason)
			}
			if result.Success != (tt.wantCategory == CategorySuccess) {
				t.Errorf("Success = %v, want %v", result.Success, tt.wantCategory == CategorySuccess)
			}
		})
	}
}
