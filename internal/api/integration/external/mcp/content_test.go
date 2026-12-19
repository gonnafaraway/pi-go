package mcp

import "testing"

const sampleImage = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jRZkAAAAASUVORK5CYII="

func TestMixedContent(t *testing.T) {
	blocks, err := decodeParts([]part{
		{Type: "text", Text: "before"},
		{Type: "image", MIMEType: "image/png", Data: sampleImage},
		{Type: "resource", Resource: &part{Blob: sampleImage}},
		{Type: "resource_link", Name: "source", URI: "test://ref"},
	})
	if err != nil || len(blocks) != 4 || blocks[1].Data != sampleImage || blocks[2].MIMEType != "image/png" ||
		blocks[3].Text != "source test://ref" {
		t.Fatal(blocks, err)
	}
	if _, err = decodeParts([]part{{Type: "image", Data: "invalid!"}}); err == nil {
		t.Fatal("invalid base64 accepted")
	}
}
