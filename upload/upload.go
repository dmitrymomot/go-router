// Package upload checks the files of a multipart form before the handler
// trusts them: a size cap for each file, and a type sniffed from the content,
// not the name or the Content-Type the client claimed.
//
//	avatar, err := upload.Open(c, "avatar", upload.Rules{
//		MaxBytes: 2 << 20,
//		Types:    []string{"image/png", "image/jpeg", "image/webp"},
//	})
//	if err != nil {
//		return err // 400, 413 or 415, with the field named
//	}
//	defer avatar.Close()
//	// avatar.ContentType is what the bytes are.
//
// The cap of the whole body stays with Router.MaxBodyBytes and
// middleware.BodyLimit; the rules here apply to each file inside it.
package upload

import (
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"strings"

	"github.com/dmitrymomot/go-router"
)

// Rules are what each file must meet. MaxBytes caps the size of one file, and
// zero sets no cap of its own. Types lists the media types allowed, as
// [http.DetectContentType] reports them from the first 512 bytes; "image/*"
// allows any image, and an empty list allows any type.
//
// Detection knows the common binary formats (images, audio, video, PDF, ZIP,
// fonts, WebAssembly) and tells text from binary. It cannot tell a DOCX from
// a ZIP, nor CSV from plain text: check those further yourself.
type Rules struct {
	Types    []string
	MaxBytes int64
}

// File is a file that met its Rules. ContentType is the sniffed type, without
// parameters. The caller closes it.
type File struct {
	multipart.File
	Header      *multipart.FileHeader
	ContentType string
}

// Open opens the first file under field and checks it against rules. A
// missing file is an [router.ErrBadRequest], a file over MaxBytes an
// [router.ErrPayloadTooLarge], and a type outside Types an
// [router.ErrUnsupportedMediaType]; each names the field.
func Open(c router.Context, field string, rules Rules) (*File, error) {
	fhs, err := filesOf(c, field)
	if err != nil {
		return nil, err
	}
	return Check(field, fhs[0], rules)
}

// OpenAll opens every file under field, for an input that takes several, and
// checks each. On an error it closes the files it opened.
func OpenAll(c router.Context, field string, rules Rules) ([]*File, error) {
	fhs, err := filesOf(c, field)
	if err != nil {
		return nil, err
	}
	files := make([]*File, 0, len(fhs))
	for _, fh := range fhs {
		f, err := Check(field, fh, rules)
		if err != nil {
			for _, open := range files {
				_ = open.Close()
			}
			return nil, err
		}
		files = append(files, f)
	}
	return files, nil
}

// Check opens fh, the file of field, and checks it against rules.
func Check(field string, fh *multipart.FileHeader, rules Rules) (*File, error) {
	if rules.MaxBytes > 0 && fh.Size > rules.MaxBytes {
		return nil, router.ErrPayloadTooLarge.
			WithMessage("the file %s is limited to %d bytes", field, rules.MaxBytes).
			WithDetails([]router.FieldError{{Field: field, Message: "is too large"}})
	}
	f, err := fh.Open()
	if err != nil {
		return nil, router.ErrInternalServerError.WithError(fmt.Errorf("upload: open %s: %w", field, err))
	}
	var head [512]byte
	n, err := io.ReadFull(f, head[:])
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		_ = f.Close()
		return nil, router.ErrInternalServerError.WithError(fmt.Errorf("upload: read %s: %w", field, err))
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		_ = f.Close()
		return nil, router.ErrInternalServerError.WithError(fmt.Errorf("upload: rewind %s: %w", field, err))
	}
	ct, _, _ := mime.ParseMediaType(http.DetectContentType(head[:n]))
	if !allowed(rules.Types, ct) {
		_ = f.Close()
		return nil, router.ErrUnsupportedMediaType.
			WithMessage("the file %s is %s, which is not allowed", field, ct).
			WithDetails([]router.FieldError{{Field: field, Message: "has a type that is not allowed"}})
	}
	return &File{File: f, Header: fh, ContentType: ct}, nil
}

// filesOf reads the files of field through the Base the context embeds:
// every router.Context does.
func filesOf(c router.Context, field string) ([]*multipart.FileHeader, error) {
	return c.(interface {
		FormFiles(name string) ([]*multipart.FileHeader, error)
	}).FormFiles(field)
}

func allowed(types []string, ct string) bool {
	if len(types) == 0 {
		return true
	}
	for _, t := range types {
		if prefix, ok := strings.CutSuffix(t, "/*"); ok {
			if strings.HasPrefix(ct, prefix+"/") {
				return true
			}
			continue
		}
		if strings.EqualFold(t, ct) {
			return true
		}
	}
	return false
}
