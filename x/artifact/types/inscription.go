package types

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"strconv"
	"strings"

	errorsmod "cosmossdk.io/errors"

	"sparkdream/tools/fileprofile"
)

// Inscriptions (docs/x-artifact-spec.md §3.17, §7.28).

const (
	// InscriptionURIScheme is the scheme of the uri that names an
	// inscription: "inscription:<id>". It is compiled, never listed in
	// allowed_uri_schemes.
	InscriptionURIScheme = "inscription"
	inscriptionURIPrefix = InscriptionURIScheme + ":"

	// MaxInscriptionDimension bounds an inscribed image's width and height
	// in pixels. It also bounds what the chain inflates to check a PNG:
	// at most 2048 * (2048*3 + 1) bytes.
	MaxInscriptionDimension uint32 = 2048

	// InscriptionDayBlocks is the length of the quota day in blocks.
	InscriptionDayBlocks int64 = 14400

	ContentTypePNG  = "image/png"
	ContentTypeJPEG = "image/jpeg"
)

// InscriptionURI returns the uri that names inscription id.
func InscriptionURI(id uint64) string {
	return inscriptionURIPrefix + strconv.FormatUint(id, 10)
}

// IsInscriptionURI reports whether raw uses the inscription scheme, well
// formed or not.
func IsInscriptionURI(raw string) bool {
	return strings.HasPrefix(raw, inscriptionURIPrefix)
}

// ParseInscriptionURI returns the id an inscription uri names. The only
// accepted form is "inscription:" followed by a positive decimal id without
// leading zeros, so one inscription has exactly one spelling.
func ParseInscriptionURI(raw string) (uint64, bool) {
	if !IsInscriptionURI(raw) {
		return 0, false
	}
	digits := raw[len(inscriptionURIPrefix):]
	if digits == "" || digits[0] == '0' || len(digits) > 20 {
		return 0, false
	}
	for _, c := range digits {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	id, err := strconv.ParseUint(digits, 10, 64)
	if err != nil {
		return 0, false
	}
	return id, true
}

// InscriptionHash is the lowercase hex SHA-256 of an inscribed file.
func InscriptionHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// InscriptionDimensions reads the pixel width and height from the header of
// a PNG or JPEG file. It only locates the two numbers; CheckInscription
// judges the file.
func InscriptionDimensions(contentType string, data []byte) (width, height uint32, err error) {
	switch contentType {
	case ContentTypePNG:
		// 8-byte signature, 4-byte length, "IHDR", width, height.
		if len(data) < 24 || string(data[12:16]) != "IHDR" {
			return 0, 0, errorsmod.Wrap(ErrInvalidInscription, "not a PNG")
		}
		return binary.BigEndian.Uint32(data[16:20]), binary.BigEndian.Uint32(data[20:24]), nil
	case ContentTypeJPEG:
		if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
			return 0, 0, errorsmod.Wrap(ErrInvalidInscription, "not a JPEG")
		}
		// Walk the segments before the first scan to the frame header
		// (SOF0 or SOF2, the only frames the profile keeps).
		pos := 2
		for pos+4 <= len(data) {
			if data[pos] != 0xFF {
				break
			}
			marker := data[pos+1]
			segLen := int(binary.BigEndian.Uint16(data[pos+2 : pos+4]))
			if segLen < 2 || pos+2+segLen > len(data) {
				break
			}
			if marker == 0xC0 || marker == 0xC2 {
				if segLen < 7 {
					break
				}
				h := binary.BigEndian.Uint16(data[pos+5 : pos+7])
				w := binary.BigEndian.Uint16(data[pos+7 : pos+9])
				return uint32(w), uint32(h), nil
			}
			if marker == 0xDA { // a scan before any frame header
				break
			}
			pos += 2 + segLen
		}
		return 0, 0, errorsmod.Wrap(ErrInvalidInscription, "JPEG has no frame header")
	default:
		return 0, 0, errorsmod.Wrapf(ErrInvalidInscription, "content type %q (only %s and %s)", contentType, ContentTypePNG, ContentTypeJPEG)
	}
}

// CheckInscription judges a file to inscribe: a listed content type, within
// maxBytes, at most MaxInscriptionDimension pixels a side, and inside the
// storage file profile (one still image, no transparency, metadata or
// colour management; tools/fileprofile). It returns the image's dimensions.
//
// The dimensions are bounded before the profile check runs, because that
// check inflates a PNG's pixel data.
func CheckInscription(contentType string, data []byte, maxBytes uint32) (width, height uint32, err error) {
	if err := CheckInscriptionSize(data, maxBytes); err != nil {
		return 0, 0, err
	}
	width, height, err = InscriptionDimensions(contentType, data)
	if err != nil {
		return 0, 0, err
	}
	if err := checkInscriptionDimensions(width, height); err != nil {
		return 0, 0, err
	}
	if err := checkProfile(contentType, data); err != nil {
		return 0, 0, errorsmod.Wrap(ErrInvalidInscription, err.Error())
	}
	return width, height, nil
}

// CheckInscriptionSize is the byte-length half of CheckInscription: not
// empty, and at most maxBytes.
func CheckInscriptionSize(data []byte, maxBytes uint32) error {
	if len(data) == 0 {
		return errorsmod.Wrap(ErrInvalidInscription, "data is empty")
	}
	if uint64(len(data)) > uint64(maxBytes) {
		return errorsmod.Wrapf(ErrInscriptionTooLarge, "%d bytes, at most %d", len(data), maxBytes)
	}
	return nil
}

// checkInscriptionDimensions: an image has pixels, at most
// MaxInscriptionDimension a side.
func checkInscriptionDimensions(width, height uint32) error {
	if width == 0 || height == 0 {
		return errorsmod.Wrapf(ErrInvalidInscription, "%dx%d pixels: an image has at least one", width, height)
	}
	if width > MaxInscriptionDimension || height > MaxInscriptionDimension {
		return errorsmod.Wrapf(ErrInscriptionTooLarge, "%dx%d pixels, at most %d a side", width, height, MaxInscriptionDimension)
	}
	return nil
}

// checkProfile runs the storage file profile and turns a panic into a
// refusal, so a file the checker mishandles is refused on every node alike.
func checkProfile(contentType string, data []byte) (err error) {
	defer func() {
		if rec := recover(); rec != nil {
			err = fileprofile.ErrOutsideProfile
		}
	}()
	return fileprofile.Check(contentType, data)
}

// ValidateBasic checks the stored shape of an inscription record.
func (i Inscription) ValidateBasic() error {
	if i.Id == 0 {
		return errorsmod.Wrap(ErrInvalidInscription, "id must be positive")
	}
	if i.ContentType != ContentTypePNG && i.ContentType != ContentTypeJPEG {
		return errorsmod.Wrapf(ErrInvalidInscription, "inscription %d: content type %q", i.Id, i.ContentType)
	}
	if !hexHashPattern.MatchString(i.Hash) {
		return errorsmod.Wrapf(ErrInvalidInscription, "inscription %d: hash must be 64 lowercase hex characters", i.Id)
	}
	if i.ByteSize == 0 {
		return errorsmod.Wrapf(ErrInvalidInscription, "inscription %d: size must be positive", i.Id)
	}
	if err := checkInscriptionDimensions(i.Width, i.Height); err != nil {
		return errorsmod.Wrapf(ErrInvalidInscription, "inscription %d: %v", i.Id, err)
	}
	if i.Fee.IsNil() || i.Fee.IsNegative() {
		return errorsmod.Wrapf(ErrInvalidInscription, "inscription %d: fee must be non-negative", i.Id)
	}
	return nil
}
