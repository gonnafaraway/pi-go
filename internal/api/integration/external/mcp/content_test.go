package mcp

import "testing"

const sampleImage = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jRZkAAAAASUVORK5CYII="

func TestMixedContent(t *testing.T) {
	image := sampleImage
	blocks, err := decodeParts("demo", []part{
		{Type: "text", Text: "before"},
		{Type: "image", MIMEType: new("image/png"), Data: sampleImage},
		{Type: "resource", Resource: &part{Blob: &image, MIMEType: new("image/png")}},
		{Type: "resource_link", Name: "source", URI: "test://ref"},
	}, saveOutput)
	if err != nil || len(blocks) != 4 || blocks[1].Data != sampleImage || blocks[2].MIMEType != "image/png" ||
		blocks[3].Text != `[Resource test://ref "source". Read it with read_mcp_resource (server "demo")]` {
		t.Fatal(blocks, err)
	}
	if _, err = decodeParts("demo", []part{{Type: "image", Data: "invalid!"}}, saveOutput); err == nil {
		t.Fatal("invalid base64 accepted")
	}
}
