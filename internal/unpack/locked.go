// =============================================================================
// File: internal/unpack/locked.go
// Author: Rohan Allison <rohanthewiz@gmail.com>
// Created: 2026-12-30
// Copyright: 2026 Rohan Allison. All rights reserved.
// =============================================================================

// locked.go reads password-protected zip entries (N-172), which archive/zip
// lists but can't open. Both ways a zip is encrypted in practice:
//
//	ZipCrypto   the original cipher: what `zip -e`, macOS and Windows write
//	            ┌────────────┬──────────────┐
//	            │ 12 bytes   │ data         │   the 12th byte is a check
//	            └────────────┴──────────────┘
//	WinZip AES  method 99, the real method in an extra field: what 7-Zip,
//	            WinZip and Keka write
//	            ┌──────┬─────────┬──────────┬──────────┐
//	            │ salt │ 2 bytes │ data     │ 10 bytes │  a check, and an
//	            └──────┴─────────┴──────────┴──────────┘  HMAC of the data
//
// Here rather than handed to a tool, as tools.go does: the password would have
// to leave ced, bsdtar mangles an encrypted symlink, and takes eight seconds to
// refuse a wrong AES password. Reading only. ZipCrypto has been broken since the
// 1990s, so nothing should be written with it; the archives exist all the same.
//
// EVERY BYTE IS CHECKED BEFORE THE ENTRY COUNTS. The check up front lets one
// wrong password in 256 (or 65536) through, so the sum over the content decides.
// Until it has, the file is in the staging folder, where a failure leaves
// nothing.

package unpack

import (
	"archive/zip"
	"compress/flate"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"fmt"
	"hash"
	"hash/crc32"
	"io"
)

// ErrPassword is a password that doesn't open the archive.
var ErrPassword = errors.New("wrong password")

// errNonsense is a password that passed the check in front of the data, and then
// the data made no sense. Nothing can tell which of the two it is.
var errNonsense = fmt.Errorf("%w, or the archive is damaged", ErrPassword)

// aesMethod is the compression method a WinZip AES entry claims to have.
const aesMethod = 99

// openLocked opens an encrypted entry with password. Reading it to the end
// without an error means the password was right and the content is whole.
func openLocked(f *zip.File, password string) (io.Reader, error) {
	raw, err := f.OpenRaw()
	if err != nil {
		return nil, err
	}
	size := int64(f.CompressedSize64)
	method, sum := f.Method, true
	var plain io.Reader
	if f.Method == aesMethod {
		plain, method, sum, err = openAES(raw, size, f.Extra, password)
	} else {
		plain, err = openZipCrypto(raw, f, password)
	}
	if err != nil {
		return nil, err
	}

	content := plain
	switch method {
	case zip.Store:
	case zip.Deflate:
		content = flate.NewReader(plain)
	default:
		return nil, zip.ErrAlgorithm
	}
	r := &checkedReader{r: content, under: plain, left: f.UncompressedSize64}
	if sum {
		r.crc, r.want = crc32.NewIEEE(), f.CRC32
	}
	return r, nil
}

// checkedReader passes an entry's content on and checks at its end that this is
// what was put in. A wrong password that got past the check byte turns up as
// nonsense for the decompressor, a bad sum or a content too long, so all of
// those are errNonsense.
type checkedReader struct {
	r     io.Reader
	under io.Reader // the decrypted stream, whose own end has a check to make
	left  uint64    // how much content the entry says it has
	crc   hash.Hash32
	want  uint32
}

// Read satisfies io.Reader.
func (c *checkedReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if uint64(n) > c.left {
		return 0, errNonsense
	}
	c.left -= uint64(n)
	if c.crc != nil {
		c.crc.Write(p[:n])
	}
	switch {
	case err == nil:
		return n, nil
	case err != io.EOF, c.left > 0, c.crc != nil && c.crc.Sum32() != c.want:
		return n, errNonsense
	}
	// The decompressor stops at the end of its data, which can be a little
	// before the end of the stream that the HMAC is over.
	if _, err := io.Copy(io.Discard, c.under); err != nil {
		return n, errNonsense
	}
	return n, io.EOF
}

// zipKeys is the state of the ZipCrypto stream cipher.
type zipKeys [3]uint32

// newZipKeys sets the cipher up with password.
func newZipKeys(password string) *zipKeys {
	k := &zipKeys{0x12345678, 0x23456789, 0x34567890}
	for i := 0; i < len(password); i++ {
		k.update(password[i])
	}
	return k
}

// update moves the state on by one byte of plain text.
func (k *zipKeys) update(b byte) {
	k[0] = crc32.IEEETable[byte(k[0])^b] ^ k[0]>>8
	k[1] = (k[1]+k[0]&0xff)*134775813 + 1
	k[2] = crc32.IEEETable[byte(k[2])^byte(k[1]>>24)] ^ k[2]>>8
}

// decrypt undoes the cipher on p, in place.
func (k *zipKeys) decrypt(p []byte) {
	for i, c := range p {
		t := k[2]&0xffff | 2
		b := c ^ byte(t*(t^1)>>8)
		k.update(b)
		p[i] = b
	}
}

// zipCryptoReader decrypts what it reads.
type zipCryptoReader struct {
	r io.Reader
	k *zipKeys
}

// Read satisfies io.Reader.
func (z *zipCryptoReader) Read(p []byte) (int, error) {
	n, err := z.r.Read(p)
	z.k.decrypt(p[:n])
	return n, err
}

// openZipCrypto reads and checks the 12 bytes in front of the data.
func openZipCrypto(raw io.Reader, f *zip.File, password string) (io.Reader, error) {
	k := newZipKeys(password)
	var head [12]byte
	if _, err := io.ReadFull(raw, head[:]); err != nil {
		return nil, err
	}
	k.decrypt(head[:])
	// The last one is the top byte of the content's sum, or of its time of day
	// when the sum wasn't known yet as the entry was begun (flag bit 3).
	want := byte(f.CRC32 >> 24)
	if f.Flags&0x8 != 0 {
		want = byte(f.ModifiedTime >> 8)
	}
	if head[11] != want {
		return nil, ErrPassword
	}
	return &zipCryptoReader{r: raw, k: k}, nil
}

// aesExtra finds the WinZip AES field among an entry's extra ones: the key's
// length in bytes, the real compression method, and whether the entry has a sum
// of its content as well (AE-1), which AE-2 leaves out because it says something
// about a short file.
func aesExtra(extra []byte) (keyLen int, method uint16, sum bool, err error) {
	for len(extra) >= 4 {
		id, n := binary.LittleEndian.Uint16(extra), int(binary.LittleEndian.Uint16(extra[2:]))
		extra = extra[4:]
		if n > len(extra) {
			break
		}
		if id == 0x9901 && n >= 7 {
			strength := int(extra[4])
			if strength < 1 || strength > 3 {
				break
			}
			return 8 + 8*strength, binary.LittleEndian.Uint16(extra[5:]), binary.LittleEndian.Uint16(extra) == 1, nil
		}
		extra = extra[n:]
	}
	return 0, 0, false, errors.New("its encryption isn't described")
}

// macLen is how much of the HMAC a WinZip AES entry keeps.
const macLen = 10

// openAES reads the salt and the check in front of the data, and returns a
// reader of the data that checks the HMAC behind it.
func openAES(raw io.Reader, size int64, extra []byte, password string) (r io.Reader, method uint16, sum bool, err error) {
	keyLen, method, sum, err := aesExtra(extra)
	if err != nil {
		return nil, 0, false, err
	}
	saltLen := keyLen / 2
	dataLen := size - int64(saltLen) - 2 - macLen
	if dataLen < 0 {
		return nil, 0, false, io.ErrUnexpectedEOF
	}
	head := make([]byte, saltLen+2)
	if _, err := io.ReadFull(raw, head); err != nil {
		return nil, 0, false, err
	}
	keys, err := pbkdf2.Key(sha1.New, password, head[:saltLen], 1000, 2*keyLen+2)
	if err != nil {
		return nil, 0, false, err
	}
	if subtle.ConstantTimeCompare(keys[2*keyLen:], head[saltLen:]) != 1 {
		return nil, 0, false, ErrPassword
	}
	block, err := aes.NewCipher(keys[:keyLen])
	if err != nil {
		return nil, 0, false, err
	}
	return &aesReader{
		r: raw, left: dataLen, block: block, used: aes.BlockSize,
		mac: hmac.New(sha1.New, keys[keyLen:2*keyLen]),
	}, method, sum, nil
}

// aesReader decrypts a WinZip AES entry: AES in counter mode, with a counter
// that starts at 1 and counts from its FIRST byte up. cipher.NewCTR counts from
// the last one, so it can't be used here.
type aesReader struct {
	r       io.Reader
	left    int64 // encrypted bytes still to come
	block   cipher.Block
	counter [aes.BlockSize]byte
	stream  [aes.BlockSize]byte
	used    int // how much of stream is spent
	mac     hash.Hash
}

// Read satisfies io.Reader.
func (a *aesReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if a.left == 0 {
		return 0, a.finish()
	}
	n, err := a.r.Read(p[:min(int64(len(p)), a.left)])
	a.left -= int64(n)
	a.mac.Write(p[:n])
	for i := range p[:n] {
		if a.used == aes.BlockSize {
			for j := range a.counter {
				if a.counter[j]++; a.counter[j] != 0 {
					break
				}
			}
			a.block.Encrypt(a.stream[:], a.counter[:])
			a.used = 0
		}
		p[i] ^= a.stream[a.used]
		a.used++
	}
	if err == io.EOF {
		err = nil
		if a.left > 0 {
			err = io.ErrUnexpectedEOF
		}
	}
	return n, err
}

// finish compares the HMAC once the data is through; io.EOF if it fits.
func (a *aesReader) finish() error {
	if a.mac == nil {
		return io.EOF // asked again after the end
	}
	var tail [macLen]byte
	if _, err := io.ReadFull(a.r, tail[:]); err != nil {
		return io.ErrUnexpectedEOF
	}
	if !hmac.Equal(a.mac.Sum(nil)[:macLen], tail[:]) {
		return errNonsense
	}
	a.mac = nil
	return io.EOF
}
