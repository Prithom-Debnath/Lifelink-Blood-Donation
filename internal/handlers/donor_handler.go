package handlers

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"lifelink/internal/models"
	"lifelink/internal/repositories"

	"github.com/gin-gonic/gin"
)

// DonorHandler defines HTTP handlers for donor CRUD operations.
type DonorHandler struct {
	repo     repositories.DonorRepository
	userRepo repositories.UserRepository
}

// NewDonorHandler creates a new DonorHandler instance with the given repository.
func NewDonorHandler(repo repositories.DonorRepository, userRepo repositories.UserRepository) *DonorHandler {
	return &DonorHandler{
		repo: repo, userRepo: userRepo,
	}
}

// CreateDonor handles POST /api/donors to register a new blood donor.
func (h *DonorHandler) CreateDonor(c *gin.Context) {
	ownerValue, exists := c.Get("userID")
	ownerID, validOwner := ownerValue.(string)
	if !exists || !validOwner || strings.TrimSpace(ownerID) == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Sign in before registering a donor"})
		return
	}

	var donor models.Donor

	// Bind request JSON payload to the Donor struct
	if err := c.ShouldBindJSON(&donor); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Invalid request payload: " + err.Error(),
		})
		return
	}
	if h.userRepo != nil {
		if err := h.populateDonorFromAccount(c, &donor); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Could not load your account details"})
			return
		}
	}
	donor.OwnerUserID = strings.TrimSpace(ownerID)
	// Validate required fields, email format, and supported blood group
	if err := donor.Validate(); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": err.Error(),
		})
		return
	}

	// Persist the donor record using the repository
	if err := h.repo.Create(c.Request.Context(), &donor); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Failed to create donor record",
		})
		return
	}

	c.JSON(http.StatusCreated, donor)
}

// ListDonors handles GET /api/donors to retrieve all registered donors.
func (h *DonorHandler) ListDonors(c *gin.Context) {
	donors, err := h.repo.List(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Failed to retrieve donors",
		})
		return
	}

	available := make([]models.Donor, 0, len(donors))
	for _, donor := range donors {
		if donor.Availability {
			donor.OwnerUserID = ""
			donor.DonationHistory = nil
			available = append(available, donor)
		}
	}
	c.JSON(http.StatusOK, available)
}

// ListMyDonors returns every donor profile owned by the authenticated account.
func (h *DonorHandler) ListMyDonors(c *gin.Context) {
	ownerValue, exists := c.Get("userID")
	ownerID, validOwner := ownerValue.(string)
	if !exists || !validOwner || strings.TrimSpace(ownerID) == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Sign in to view your donor profiles"})
		return
	}

	accountEmailValue, _ := c.Get("userEmail")
	accountEmail, _ := accountEmailValue.(string)
	if claimer, ok := h.repo.(repositories.LegacyDonorClaimer); ok && strings.TrimSpace(accountEmail) != "" {
		if err := claimer.ClaimLegacyByEmail(c.Request.Context(), accountEmail, ownerID); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to link your older donor profile"})
			return
		}
	}

	donors, err := h.repo.List(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to retrieve your donor profiles"})
		return
	}

	mine := make([]models.Donor, 0)
	for _, donor := range donors {
		if donor.OwnerUserID == ownerID {
			mine = append(mine, donor)
		}
	}
	c.JSON(http.StatusOK, mine)
}

// SetMyDonorAvailability submits or removes the signed-in account's donor listing.
func (h *DonorHandler) SetMyDonorAvailability(c *gin.Context) {
	ownerValue, exists := c.Get("userID")
	ownerID, validOwner := ownerValue.(string)
	if !exists || !validOwner || strings.TrimSpace(ownerID) == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Sign in to manage your donor listing"})
		return
	}
	if h.userRepo == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Account details are unavailable"})
		return
	}

	var request struct {
		Availability *bool    `json:"availability"`
		Latitude     *float64 `json:"latitude"`
		Longitude    *float64 `json:"longitude"`
	}
	if err := c.ShouldBindJSON(&request); err != nil || request.Availability == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Choose whether to submit or unsubmit your donor listing"})
		return
	}

	user, err := h.userRepo.FindByID(c.Request.Context(), ownerID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Account details not found"})
		return
	}
	if claimer, ok := h.repo.(repositories.LegacyDonorClaimer); ok {
		if err := claimer.ClaimLegacyByEmail(c.Request.Context(), user.Email, ownerID); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Could not load your donor listing"})
			return
		}
	}
	donors, err := h.repo.List(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Could not load donor listings"})
		return
	}
	owned := make([]models.Donor, 0)
	for _, donor := range donors {
		if donor.OwnerUserID == ownerID {
			owned = append(owned, donor)
		}
	}
	ownedRepo, ok := h.repo.(repositories.OwnedDonorRepository)
	if len(owned) > 0 && !ok {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Donor ownership checks are unavailable"})
		return
	}

	if *request.Availability {
		lat, lng := request.Latitude, request.Longitude
		if lat == nil && lng == nil && len(owned) > 0 {
			lat, lng = owned[0].Latitude, owned[0].Longitude
		}
		donor := models.Donor{
			OwnerUserID: ownerID, Name: user.Name, Email: user.Email, Phone: user.Phone,
			BloodGroup: user.BloodGroup, City: user.City, ProfileImage: user.ProfileImage,
			Latitude: lat, Longitude: lng, Availability: true,
		}
		if err := donor.Validate(); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Complete your account name, email, phone, blood group, and location first"})
			return
		}
		if len(owned) == 0 {
			if err := h.repo.Create(c.Request.Context(), &donor); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "Could not submit your donor listing"})
				return
			}
		} else {
			for i, existing := range owned {
				if i == 0 {
					donor.ID = existing.ID
					if err := ownedRepo.UpdateOwned(c.Request.Context(), existing.ID.Hex(), ownerID, &donor); err != nil {
						c.JSON(http.StatusInternalServerError, gin.H{"error": "Could not submit your donor listing"})
						return
					}
					continue
				}
				existing.Availability = false
				if err := ownedRepo.UpdateOwned(c.Request.Context(), existing.ID.Hex(), ownerID, &existing); err != nil {
					c.JSON(http.StatusInternalServerError, gin.H{"error": "Could not update your older donor listing"})
					return
				}
			}
		}
	} else {
		for _, existing := range owned {
			existing.Availability = false
			if err := ownedRepo.UpdateOwned(c.Request.Context(), existing.ID.Hex(), ownerID, &existing); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "Could not unsubmit your donor listing"})
				return
			}
		}
	}
	c.JSON(http.StatusOK, gin.H{"availability": *request.Availability})
}

func (h *DonorHandler) populateDonorFromAccount(c *gin.Context, donor *models.Donor) error {
	ownerValue, exists := c.Get("userID")
	ownerID, ok := ownerValue.(string)
	if !exists || !ok || strings.TrimSpace(ownerID) == "" || h.userRepo == nil {
		return errors.New("authenticated account not found")
	}
	user, err := h.userRepo.FindByID(c.Request.Context(), ownerID)
	if err != nil {
		return err
	}
	donor.Name = user.Name
	donor.Email = user.Email
	donor.Phone = user.Phone
	donor.BloodGroup = user.BloodGroup
	donor.City = user.City
	donor.ProfileImage = user.ProfileImage
	donor.OwnerUserID = ownerID
	return nil
}

// GetDonorByID handles GET /api/donors/:id to retrieve a specific donor by their ObjectID.
func (h *DonorHandler) GetDonorByID(c *gin.Context) {
	id := c.Param("id")

	donor, err := h.repo.FindByID(c.Request.Context(), id)
	if err != nil {
		if errors.Is(err, repositories.ErrInvalidID) {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "Invalid donor ID format",
			})
			return
		}
		if errors.Is(err, repositories.ErrNotFound) {
			c.JSON(http.StatusNotFound, gin.H{
				"error": "Donor not found",
			})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Failed to retrieve donor",
		})
		return
	}

	donor.OwnerUserID = ""
	donor.DonationHistory = nil
	c.JSON(http.StatusOK, donor)
}

// UpdateDonor handles PUT /api/donors/:id to update an existing donor record.
func (h *DonorHandler) UpdateDonor(c *gin.Context) {
	id := c.Param("id")

	var donor models.Donor
	if err := c.ShouldBindJSON(&donor); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Invalid request payload: " + err.Error(),
		})
		return
	}

	if h.userRepo != nil {
		if err := h.populateDonorFromAccount(c, &donor); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Could not load your account details"})
			return
		}
	}
	// Validate required fields, email format, and supported blood group
	if err := donor.Validate(); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": err.Error(),
		})
		return
	}

	ownerID, _ := c.Get("userID")
	ownedRepo, ok := h.repo.(repositories.OwnedDonorRepository)
	if !ok {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Ownership checks are unavailable"})
		return
	}
	if err := ownedRepo.UpdateOwned(c.Request.Context(), id, ownerID.(string), &donor); err != nil {
		if errors.Is(err, repositories.ErrInvalidID) {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "Invalid donor ID format",
			})
			return
		}
		if errors.Is(err, repositories.ErrNotFound) {
			c.JSON(http.StatusNotFound, gin.H{
				"error": "Donor not found",
			})
			return
		}
		if errors.Is(err, repositories.ErrDonorForbidden) {
			c.JSON(http.StatusForbidden, gin.H{"error": "Only the account that registered this donor can update it"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Failed to update donor",
		})
		return
	}

	// Fetch and return the updated document
	updated, err := h.repo.FindByID(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Donor was updated but could not be reloaded"})
		return
	}

	c.JSON(http.StatusOK, updated)
}

// RecordDonation handles POST /api/donors/:id/donations.
func (h *DonorHandler) RecordDonation(c *gin.Context) {
	var payload struct {
		DonationDate string `json:"donation_date"`
		Location     string `json:"location"`
	}
	if err := c.ShouldBindJSON(&payload); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request payload: " + err.Error()})
		return
	}
	dateText := strings.TrimSpace(payload.DonationDate)
	donationDate, err := time.Parse("2006-01-02", dateText)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "donation_date must use YYYY-MM-DD format"})
		return
	}
	bdTime := time.Now().In(time.FixedZone("Asia/Dhaka", 6*60*60))
	today := bdTime.Format("2006-01-02")
	if dateText > today {
		c.JSON(http.StatusBadRequest, gin.H{"error": "donation_date cannot be in the future"})
		return
	}

	donationDate = donationDate.UTC()
	donation := models.DonationRecord{
		DonationDate: donationDate,
		Location:     strings.TrimSpace(payload.Location),
	}
	ownerID, _ := c.Get("userID")
	ownedRepo, ok := h.repo.(repositories.OwnedDonorRepository)
	if !ok {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Ownership checks are unavailable"})
		return
	}
	if err := ownedRepo.RecordDonationOwned(c.Request.Context(), c.Param("id"), ownerID.(string), donation); err != nil {
		switch {
		case errors.Is(err, repositories.ErrInvalidID):
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid donor ID format"})
		case errors.Is(err, repositories.ErrNotFound):
			c.JSON(http.StatusNotFound, gin.H{"error": "Donor not found"})
		case errors.Is(err, repositories.ErrDonorForbidden):
			c.JSON(http.StatusForbidden, gin.H{"error": "Only the account that registered this donor can record donations"})
		case errors.Is(err, repositories.ErrDuplicateDonationDate):
			c.JSON(http.StatusConflict, gin.H{"error": "A donation is already recorded for this date"})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to record donation"})
		}
		return
	}

	nextReminder := donationDate.AddDate(0, 0, models.DonationReminderIntervalDays)
	c.JSON(http.StatusCreated, gin.H{
		"donation_date":      dateText,
		"next_reminder_date": nextReminder.Format("2006-01-02"),
	})
}

// DeleteDonor handles DELETE /api/donors/:id to delete an existing donor record.
func (h *DonorHandler) DeleteDonor(c *gin.Context) {
	id := c.Param("id")

	ownerID, _ := c.Get("userID")
	ownedRepo, ok := h.repo.(repositories.OwnedDonorRepository)
	if !ok {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Ownership checks are unavailable"})
		return
	}
	if err := ownedRepo.DeleteOwned(c.Request.Context(), id, ownerID.(string)); err != nil {
		if errors.Is(err, repositories.ErrInvalidID) {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "Invalid donor ID format",
			})
			return
		}
		if errors.Is(err, repositories.ErrNotFound) {
			c.JSON(http.StatusNotFound, gin.H{
				"error": "Donor not found",
			})
			return
		}
		if errors.Is(err, repositories.ErrDonorForbidden) {
			c.JSON(http.StatusForbidden, gin.H{"error": "Only the account that registered this donor can delete it"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Failed to delete donor",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "Donor deleted successfully",
	})
}
