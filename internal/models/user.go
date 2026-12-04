package models

import (
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"golang.org/x/crypto/bcrypt"
)

// User represents an authenticated application user stored in MongoDB.
// Notice that the Password field has json:"-" so plain-text or hashed passwords
// are NEVER returned in JSON API responses.
type User struct {
	ID           bson.ObjectID `bson:"_id,omitempty" json:"id"`
	Name         string        `bson:"name" json:"name"`
	Email        string        `bson:"email" json:"email"`
	Phone        string        `bson:"phone" json:"phone"`
	BloodGroup   string        `bson:"blood_group" json:"blood_group"`
	City         string        `bson:"city" json:"city"`
	ProfileImage string        `bson:"profile_image,omitempty" json:"profile_image,omitempty"`
	Password     string        `bson:"password" json:"-"`
	CreatedAt    time.Time     `bson:"created_at" json:"created_at"`
	UpdatedAt    time.Time     `bson:"updated_at" json:"updated_at"`
}

// Validate checks for required user fields.
func (u *User) Validate() error {
	if strings.TrimSpace(u.Name) == "" {
		return errors.New("name is required")
	}
	if strings.TrimSpace(u.Email) == "" {
		return errors.New("email is required")
	}
	if !IsValidEmail(u.Email) {
		return errors.New("invalid email format")
	}
	if strings.TrimSpace(u.Password) == "" {
		return errors.New("password hash is required")
	}
	return nil
}

// RegisterRequest holds the JSON payload sent by clients to register a new user account.
type RegisterRequest struct {
	Name         string `json:"name"`
	Email        string `json:"email"`
	Phone        string `json:"phone"`
	BloodGroup   string `json:"blood_group"`
	City         string `json:"city"`
	ProfileImage string `json:"profile_image"`
	Password     string `json:"password"`
}

// UpdateAccountDetailsRequest contains editable contact and donor details for an existing account.
type UpdateAccountDetailsRequest struct {
	Name         string `json:"name"`
	Phone        string `json:"phone"`
	BloodGroup   string `json:"blood_group"`
	City         string `json:"city"`
	ProfileImage string `json:"profile_image"`
}

func (r *UpdateAccountDetailsRequest) Validate() error {
	hasName := strings.TrimSpace(r.Name) != ""
	hasContactDetails := strings.TrimSpace(r.Phone) != "" ||
		strings.TrimSpace(r.BloodGroup) != "" || strings.TrimSpace(r.City) != ""
	if !hasContactDetails {
		if !hasName && r.ProfileImage == "" {
			return errors.New("provide account details or a profile picture")
		}
		return ValidateProfileImage(r.ProfileImage)
	}
	if strings.TrimSpace(r.Phone) == "" {
		return errors.New("phone is required")
	}
	if !IsValidBloodGroup(r.BloodGroup) {
		return errors.New("valid blood group is required")
	}
	if strings.TrimSpace(r.City) == "" {
		return errors.New("location is required")
	}
	if err := ValidateProfileImage(r.ProfileImage); err != nil {
		return err
	}
	return nil
}

// ValidateProfileImage accepts an optional, small JPEG or PNG data URL.
func ValidateProfileImage(data string) error {
	data = strings.TrimSpace(data)
	if data == "" {
		return nil
	}

	const maxImageBytes = 512 * 1024
	prefix := ""
	contentType := ""
	switch {
	case strings.HasPrefix(data, "data:image/jpeg;base64,"):
		prefix, contentType = "data:image/jpeg;base64,", "image/jpeg"
	case strings.HasPrefix(data, "data:image/png;base64,"):
		prefix, contentType = "data:image/png;base64,", "image/png"
	default:
		return errors.New("profile picture must be a JPEG or PNG image")
	}

	decoded, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(data, prefix))
	if err != nil || len(decoded) == 0 {
		return errors.New("profile picture is not a valid image")
	}
	if len(decoded) > maxImageBytes {
		return errors.New("profile picture must be smaller than 512 KB")
	}
	if http.DetectContentType(decoded) != contentType {
		return errors.New("profile picture file type does not match its contents")
	}
	return nil
}

// Validate checks that all required fields are present and conform to basic rules.
func (r *RegisterRequest) Validate() error {
	if strings.TrimSpace(r.Name) == "" {
		return errors.New("name is required")
	}
	if strings.TrimSpace(r.Email) == "" {
		return errors.New("email is required")
	}
	if !IsValidEmail(r.Email) {
		return errors.New("invalid email format")
	}
	if len(r.Password) < 6 {
		return errors.New("password must be at least 6 characters long")
	}
	if strings.TrimSpace(r.Phone) == "" {
		return errors.New("phone is required")
	}
	if !IsValidBloodGroup(r.BloodGroup) {
		return errors.New("valid blood group is required")
	}
	if strings.TrimSpace(r.City) == "" {
		return errors.New("location is required")
	}
	if err := ValidateProfileImage(r.ProfileImage); err != nil {
		return err
	}
	return nil
}

// LoginRequest holds the JSON payload sent by clients to log into an existing account.
type LoginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// Validate checks that login credentials are provided.
func (l *LoginRequest) Validate() error {
	if strings.TrimSpace(l.Email) == "" {
		return errors.New("email is required")
	}
	if !IsValidEmail(l.Email) {
		return errors.New("invalid email format")
	}
	if strings.TrimSpace(l.Password) == "" {
		return errors.New("password is required")
	}
	return nil
}

// HashPassword hashes a plain-text password using bcrypt.
func HashPassword(password string) (string, error) {
	bytes, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(bytes), nil
}

// CheckPasswordHash verifies a plain-text password against a bcrypt hash.
func CheckPasswordHash(password, hash string) bool {
	err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password))
	return err == nil
}
