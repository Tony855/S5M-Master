package agent

import (
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"regexp"
	"strings"

	"github.com/golang-jwt/jwt/v5"
)

var machineCodePattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

type Identity struct {
	MachineCode       string
	CredentialVersion string
}

func ValidateRegistrationInput(machineCode, secret string) (string, string, string) {
	machineCode = strings.TrimSpace(machineCode)
	secret = strings.TrimSpace(secret)
	if machineCode == "__GLOBAL__" || len(machineCode) < 1 || len(machineCode) > 64 || !machineCodePattern.MatchString(machineCode) {
		return machineCode, secret, "机器码格式错误"
	}
	if len(secret) < 1 || len(secret) > 256 {
		return machineCode, secret, "专属 Token 长度无效"
	}
	return machineCode, secret, ""
}

func ConstantTimeSecretEqual(left, right string) bool {
	return subtle.ConstantTimeCompare([]byte(left), []byte(right)) == 1
}

func ParseBearerToken(header string, signingKey []byte) (Identity, error) {
	if !strings.HasPrefix(header, "Bearer ") {
		return Identity{}, fmt.Errorf("缺少 Agent Token")
	}
	token, err := jwt.Parse(strings.TrimPrefix(header, "Bearer "), func(t *jwt.Token) (any, error) {
		if t.Method.Alg() != jwt.SigningMethodHS256.Alg() {
			return nil, fmt.Errorf("不支持的 JWT 签名算法")
		}
		return signingKey, nil
	}, jwt.WithValidMethods([]string{"HS256"}))
	if err != nil || token == nil || !token.Valid {
		return Identity{}, fmt.Errorf("无效或已过期的 Agent Token")
	}
	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return Identity{}, fmt.Errorf("Agent Token claims 无效")
	}
	code, codeOK := claims["sub"].(string)
	role, roleOK := claims["role"].(string)
	version, versionOK := claims["ver"].(string)
	if !codeOK || code == "" || code == "__GLOBAL__" || !roleOK || role != "agent" || !versionOK || version == "" {
		return Identity{}, fmt.Errorf("Agent 身份无效")
	}
	return Identity{MachineCode: code, CredentialVersion: version}, nil
}

func ValidateCredential(machineToken, legacyToken, version string) bool {
	if strings.TrimSpace(machineToken) == "" || machineToken == legacyToken {
		return false
	}
	return version == CredentialVersion(machineToken)
}

func CredentialVersion(machineToken string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(machineToken)))
}

func SignBearerToken(machineCode, machineToken string, signingKey []byte) (string, error) {
	claims := jwt.MapClaims{
		"sub": machineCode,
		"role": "agent",
		"ver": CredentialVersion(machineToken),
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(signingKey)
}
