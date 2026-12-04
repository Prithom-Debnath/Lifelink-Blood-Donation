package models

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// Allowed blood request status values.
const (
	StatusOpen      = "open"
	StatusFulfilled = "fulfilled"
)

// DonorOffer records a signed-in volunteer's pledge to donate for a blood request.
type DonorOffer struct {
	UserID     string    `bson:"user_id" json:"user_id"`
	Name       string    `bson:"name" json:"name"`
	Phone      string    `bson:"phone" json:"phone"`
	BloodGroup string    `bson:"blood_group" json:"blood_group"`
	City       string    `bson:"city,omitempty" json:"city,omitempty"`
	Note       string    `bson:"note,omitempty" json:"note,omitempty"`
	OfferedAt  time.Time `bson:"offered_at" json:"offered_at"`
}

// BloodRequest represents an urgent patient request for blood donation stored in MongoDB.
type BloodRequest struct {
	ID           bson.ObjectID `bson:"_id,omitempty" json:"id"`
	OwnerUserID  string        `bson:"owner_user_id,omitempty" json:"owner_user_id,omitempty"`
	PatientName  string        `bson:"patient_name" json:"patient_name"`
	BloodGroup   string        `bson:"blood_group" json:"blood_group"`
	BagsNeeded   int           `bson:"bags_needed,omitempty" json:"bags_needed,omitempty"`
	Hospital     string        `bson:"hospital" json:"hospital"`
	City         string        `bson:"city" json:"city"`
	ContactPhone string        `bson:"contact_phone" json:"contact_phone"`
	Status       string        `bson:"status" json:"status"`
	Urgency      string        `bson:"urgency" json:"urgency"`
	Latitude     *float64      `bson:"latitude,omitempty" json:"latitude,omitempty"`
	Longitude    *float64      `bson:"longitude,omitempty" json:"longitude,omitempty"`
	Offers       []DonorOffer  `bson:"offers,omitempty" json:"offers,omitempty"`
	CreatedAt    time.Time     `bson:"created_at" json:"created_at"`
	UpdatedAt    time.Time     `bson:"updated_at" json:"updated_at"`
}

// UnmarshalJSON provides flexible deserialization accepting either snake_case
// (e.g. patient_name, blood_group, contact_phone) or camelCase (e.g. patientName, bloodGroup, contactPhone).
func (r *BloodRequest) UnmarshalJSON(data []byte) error {
	type Alias BloodRequest
	aux := &struct {
		PatientNameCamel  string `json:"patientName"`
		BloodGroupCamel   string `json:"bloodGroup"`
		ContactPhoneCamel string `json:"contactPhone"`
		BagsNeededCamel   int    `json:"bagsNeeded"`
		*Alias
	}{
		Alias: (*Alias)(r),
	}

	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}

	if r.PatientName == "" && aux.PatientNameCamel != "" {
		r.PatientName = aux.PatientNameCamel
	}
	if r.BloodGroup == "" && aux.BloodGroupCamel != "" {
		r.BloodGroup = aux.BloodGroupCamel
	}
	if r.ContactPhone == "" && aux.ContactPhoneCamel != "" {
		r.ContactPhone = aux.ContactPhoneCamel
	}
	if r.BagsNeeded == 0 && aux.BagsNeededCamel != 0 {
		r.BagsNeeded = aux.BagsNeededCamel
	}

	return nil
}

// Validate checks for required fields, supported blood groups, allowed statuses, urgency, and valid coordinates.
func (r *BloodRequest) Validate() error {
	if strings.TrimSpace(r.PatientName) == "" {
		return errors.New("patient_name is required")
	}
	if strings.TrimSpace(r.BloodGroup) == "" {
		return errors.New("blood_group is required")
	}
	if !IsValidBloodGroup(r.BloodGroup) {
		return errors.New("invalid blood group: must be one of A+, A-, B+, B-, AB+, AB-, O+, O-")
	}
	if strings.TrimSpace(r.Hospital) == "" {
		return errors.New("hospital is required")
	}
	if strings.TrimSpace(r.City) == "" {
		return errors.New("city is required")
	}
	if strings.TrimSpace(r.ContactPhone) == "" {
		return errors.New("contact_phone is required")
	}
	if strings.TrimSpace(r.Status) != "" && !IsValidStatus(r.Status) {
		return errors.New("invalid status: must be one of open or fulfilled")
	}
	if strings.TrimSpace(r.Urgency) != "" && !IsValidUrgency(r.Urgency) {
		return errors.New("invalid urgency: must be one of normal, urgent, critical")
	}
	if r.BagsNeeded < 0 || r.BagsNeeded > 10 {
		return errors.New("bags_needed must be between 1 and 10")
	}
	if !IsValidCoordinates(r.Latitude, r.Longitude) {
		return errors.New("invalid coordinates: latitude must be between -90 and 90, longitude between -180 and 180")
	}
	return nil
}
