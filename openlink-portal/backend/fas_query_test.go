package main

import "testing"

func TestExtractOpenNDSFASParameterPreservesLiteralPlus(t *testing.T) {
	got, err := extractOpenNDSFASParameter("ip=192.0.2.10&fas=+w==")
	if err != nil {
		t.Fatalf("extract FAS parameter: %v", err)
	}
	if got != "+w==" {
		t.Fatalf("got %q, want %q", got, "+w==")
	}
}

func TestExtractOpenNDSFASParameterDecodesEscapedPlus(t *testing.T) {
	got, err := extractOpenNDSFASParameter("fas=%2Bw%3D%3D")
	if err != nil {
		t.Fatalf("extract escaped FAS parameter: %v", err)
	}
	if got != "+w==" {
		t.Fatalf("got %q, want %q", got, "+w==")
	}
}

func TestExtractOpenNDSFASParameterRejectsDuplicate(t *testing.T) {
	_, err := extractOpenNDSFASParameter("fas=YWJj&fas=ZGVm")
	if err == nil {
		t.Fatal("duplicate FAS parameters were accepted")
	}
}

func TestExtractOpenNDSFASParameterRejectsMissing(t *testing.T) {
	_, err := extractOpenNDSFASParameter("ip=192.0.2.10")
	if err == nil {
		t.Fatal("missing FAS parameter was accepted")
	}
}

func TestExtractOpenNDSFASParameterRejectsMalformedEscape(t *testing.T) {
	_, err := extractOpenNDSFASParameter("fas=%2")
	if err == nil {
		t.Fatal("malformed URL encoding was accepted")
	}
}

func TestExtractOpenNDSFASParameterRejectsOversizedValue(t *testing.T) {
	value := make([]byte, maxFASQueryBytes+1)
	for i := range value {
		value[i] = 'A'
	}
	_, err := extractOpenNDSFASParameter("fas=" + string(value))
	if err == nil {
		t.Fatal("oversized FAS parameter was accepted")
	}
}
