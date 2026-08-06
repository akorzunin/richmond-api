package tests

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"

	"github.com/gin-gonic/gin"
)

type UrlQueryParams map[string][]string

func validJPEG() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x * 60), G: uint8(y * 60), B: 120, A: 255})
		}
	}
	var data bytes.Buffer
	_ = jpeg.Encode(&data, img, &jpeg.Options{Quality: 90})
	return data.Bytes()
}

// createTestRequest creates a multipart form request with optional file
func createTestRequest(
	method, _url string,
	data string,
	filename string,
	query UrlQueryParams,
) (*http.Request, error) {
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)

	// Add JSON data field
	if data != "" {
		err := writer.WriteField("data", data)
		if err != nil {
			return nil, err
		}
	}

	// Add file if provided
	if filename != "" {
		part, err := writer.CreateFormFile("file", filename)
		if err != nil {
			return nil, err
		}
		_, err = part.Write(validJPEG())
		if err != nil {
			return nil, err
		}
	}

	writer.Close()
	req, err := http.NewRequest(method, _url+"?"+url.Values(query).Encode(), body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	return req, nil
}

// testAuthMiddleware is a simple auth middleware for tests.
// It validates the Bearer token against the provided token parameter.
func testAuthMiddleware(token string) gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" {
			c.JSON(
				http.StatusUnauthorized,
				gin.H{"error": "authorization header required"},
			)
			c.Abort()
			return
		}

		var t string
		if len(authHeader) > 7 && authHeader[:7] == "Bearer " {
			t = authHeader[7:]
		} else {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid authorization header format"})
			c.Abort()
			return
		}

		if t != token {
			c.JSON(
				http.StatusUnauthorized,
				gin.H{"error": "invalid or expired token"},
			)
			c.Abort()
			return
		}

		c.Set("user_id", int32(42))
		c.Next()
	}
}

// TestReqNoAuth executes a request without authorization
func TestReqNoAuth(
	method, path, data, filename string,
	handlerFunc gin.HandlerFunc,
	query UrlQueryParams,
) (*http.Response, error) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Handle(method, path, handlerFunc)

	req, _ := createTestRequest(method, path, data, filename, query)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w.Result(), nil
}

// testReq executes a request with the given handler and auth
func TestReq(
	method, path, data, filename string,
	handlerFunc gin.HandlerFunc,
	query UrlQueryParams,
) (*http.Response, error) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	token := "test-token"
	router.Use(testAuthMiddleware(token))
	router.Handle(method, path, handlerFunc)

	req, _ := createTestRequest(method, path, data, filename, query)
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w.Result(), nil
}

// TestReqWithFileContent executes a request with custom file content
func TestReqWithFileContent(
	method, path, data, filename string,
	fileContent []byte,
	handlerFunc gin.HandlerFunc,
) (*http.Response, error) {
	return testReqWithAuthAndFile(
		method,
		path,
		data,
		filename,
		fileContent,
		handlerFunc,
		"test-token",
	)
}

// testReqWithAuthAndFile executes a request with auth token and custom file content
func testReqWithAuthAndFile(
	method, path, data, filename string,
	fileContent []byte,
	handlerFunc gin.HandlerFunc,
	token string,
) (*http.Response, error) {
	gin.SetMode(gin.TestMode)
	router := gin.New()

	router.Use(testAuthMiddleware(token))
	router.Handle(method, path, handlerFunc)

	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)

	if data != "" {
		writer.WriteField("data", data)
	}
	if filename != "" {
		part, err := writer.CreateFormFile("file", filename)
		if err != nil {
			return nil, err
		}
		if len(fileContent) > 0 {
			part.Write(fileContent)
		}
	}
	writer.Close()

	req, err := http.NewRequest(method, path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)

	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w.Result(), nil
}
