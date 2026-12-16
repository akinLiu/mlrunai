package secure

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"time"
)

// AssetURLTTL is the validity window of signed asset content URLs.
const AssetURLTTL = 24 * time.Hour

// SignAssetPayload computes hex(HMAC_SHA256(secret, assetID+"|"+userID+"|"+exp)).
func SignAssetPayload(secret, assetID, userID string, exp int64) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(assetID))
	mac.Write([]byte("|"))
	mac.Write([]byte(userID))
	mac.Write([]byte("|"))
	mac.Write([]byte(strconv.FormatInt(exp, 10)))
	return hex.EncodeToString(mac.Sum(nil))
}

// VerifyAssetSignature checks a provided signature against the expected HMAC
// in constant time. The signature must be a 64-character hex string.
func VerifyAssetSignature(secret, assetID, userID, sig string, exp int64) bool {
	if len(sig) != 64 {
		return false
	}
	provided, err := hex.DecodeString(sig)
	if err != nil {
		return false
	}
	expected, err := hex.DecodeString(SignAssetPayload(secret, assetID, userID, exp))
	if err != nil {
		return false
	}
	return hmac.Equal(provided, expected)
}

// SignedAssetURL builds the full signed download URL for an asset.
func SignedAssetURL(publicBaseURL, secret, assetID, userID string, now time.Time) string {
	exp := now.Add(AssetURLTTL).Unix()
	sig := SignAssetPayload(secret, assetID, userID, exp)
	return strings.TrimRight(publicBaseURL, "/") + "/api/files/" + assetID + "?exp=" + strconv.FormatInt(exp, 10) + "&sig=" + sig
}

// GenerateNumericCode returns a cryptographically random n-digit numeric code
// (zero-padded), e.g. n=6 yields "004821".
func GenerateNumericCode(n int) (string, error) {
	if n <= 0 {
		return "", fmt.Errorf("invalid code length %d", n)
	}
	max := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(n)), nil)
	v, err := rand.Int(rand.Reader, max)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%0*d", n, v.Int64()), nil
}

// GenerateVerificationCode returns a 6-digit email verification code.
func GenerateVerificationCode() (string, error) {
	return GenerateNumericCode(6)
}

// GenerateAPIKeySecret creates a new API key secret of the form
// "sk_live_" followed by 48 hex characters (24 random bytes).
func GenerateAPIKeySecret() (string, error) {
	suffix, err := RandomHex(24)
	if err != nil {
		return "", err
	}
	return "sk_live_" + suffix, nil
}
