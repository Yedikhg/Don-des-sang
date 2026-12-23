package utils

import (
	"bytes"
	"github.com/gofiber/fiber/v2"
	"mime/multipart"
	"net/http/httptest"
	"net/textproto"
	"testing"
)

func TestDocumentContentTypeCannotBeForged(t *testing.T) {
	app := fiber.New()
	app.Post("/upload", func(c *fiber.Ctx) error {
		if _, err := ExtractDocumentFile(c, "license", 1024); err != nil {
			return c.SendStatus(400)
		}
		return c.SendStatus(200)
	})
	for _, tc := range []struct {
		data     string
		expected int
	}{{"<html>malformed document</html>", 400}, {"%PDF-1.4\nfixture document\n", 200}} {
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		part, err := mw.CreatePart(textproto.MIMEHeader{"Content-Disposition": {`form-data; name="license"; filename="fixture.pdf"`}, "Content-Type": {"application/pdf"}})
		if err != nil {
			t.Fatal(err)
		}
		_, _ = part.Write([]byte(tc.data))
		_ = mw.Close()
		req := httptest.NewRequest("POST", "/upload", &body)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		res, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != tc.expected {
			t.Errorf("content detection status=%d want=%d", res.StatusCode, tc.expected)
		}
	}
}
