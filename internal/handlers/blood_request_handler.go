package handlers

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"

	"lifelink/internal/models"
	"lifelink/internal/notifications"
	"lifelink/internal/repositories"

	"github.com/gin-gonic/gin"
)

// BloodRequestHandler defines HTTP handlers for blood request operations.
type BloodRequestHandler struct {
	repo          repositories.BloodRequestRepository
	donorRepo     repositories.DonorRepository
	userRepo      repositories.UserRepository
	emailNotifier *notifications.EmailNotifier
}

// NewBloodRequestHandler creates a new BloodRequestHandler instance with the given repository.
func NewBloodRequestHandler(repo repositories.BloodRequestRepository, donorRepo repositories.DonorRepository, emailNotifier *notifications.EmailNotifier) *BloodRequestHandler {
	return &BloodRequestHandler{
		repo:          repo,
		donorRepo:     donorRepo,
		emailNotifier: emailNotifier,
	}
}

// WithUserRepo attaches a UserRepository for resolving volunteer details on donor offers.
func (h *BloodRequestHandler) WithUserRepo(userRepo repositories.UserRepository) *BloodRequestHandler {
	h.userRepo = userRepo
	return h
}

// CreateBloodRequest handles POST /api/requests to create a new patient blood request.
func (h *BloodRequestHandler) CreateBloodRequest(c *gin.Context) {
	var req models.BloodRequest

	// Bind request JSON payload to the BloodRequest struct
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Invalid request payload: " + err.Error(),
		})
		return
	}
	ownerValue, exists := c.Get("userID")
	ownerID, validOwner := ownerValue.(string)
	if !exists || !validOwner || strings.TrimSpace(ownerID) == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Sign in before submitting a blood request"})
		return
	}
	req.OwnerUserID = strings.TrimSpace(ownerID)
	requestedStatus := strings.ToLower(strings.TrimSpace(req.Status))
	if requestedStatus != "" && !models.IsValidStatus(requestedStatus) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid status: must be one of open or fulfilled"})
		return
	}
	if requestedStatus == models.StatusFulfilled {
		c.JSON(http.StatusBadRequest, gin.H{"error": "new blood requests must start as open"})
		return
	}
	req.Status = models.StatusOpen

	if req.BagsNeeded == 0 {
		req.BagsNeeded = 1
	}

	// Default urgency to "normal" if omitted
	if strings.TrimSpace(req.Urgency) == "" {
		req.Urgency = models.UrgencyNormal
	} else {
		req.Urgency = models.NormalizeUrgency(req.Urgency)
	}

	// Validate required fields, supported blood group, allowed status, and valid coordinates
	if err := req.Validate(); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": err.Error(),
		})
		return
	}

	// Persist the blood request record using the repository
	if err := h.repo.Create(c.Request.Context(), &req); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Failed to create blood request",
		})
		return
	}
	sent := h.notifyMatchingDonors(c.Request.Context(), &req)
	c.Header("X-Notifications-Sent", fmt.Sprint(sent))

	c.JSON(http.StatusCreated, req)
}

func (h *BloodRequestHandler) notifyMatchingDonors(parent context.Context, req *models.BloodRequest) int {
	if (req.Urgency != models.UrgencyUrgent && req.Urgency != models.UrgencyCritical) ||
		h.donorRepo == nil || h.emailNotifier == nil || !h.emailNotifier.Enabled() {
		return 0
	}

	ctx, cancel := context.WithTimeout(parent, 15*time.Second)
	defer cancel()
	donors, err := h.donorRepo.List(ctx)
	if err != nil {
		log.Printf("LifeLink could not load donors for request notifications: %v", err)
		return 0
	}

	now := time.Now().UTC()
	location := strings.ToLower(strings.TrimSpace(req.City))
	recipients := make([]string, 0)
	for _, donor := range donors {
		if !donor.Availability || !models.IsBloodCompatible(donor.BloodGroup, req.BloodGroup) {
			continue
		}
		if cooldown, _, _ := donor.CooldownStatus(now); cooldown {
			continue
		}
		if !strings.Contains(strings.ToLower(strings.TrimSpace(donor.City)), location) {
			continue
		}
		recipients = append(recipients, donor.Email)
	}
	if len(recipients) == 0 {
		return 0
	}

	sent, err := h.emailNotifier.SendBloodRequestAlert(ctx, recipients, req)
	if err != nil {
		log.Printf("LifeLink could not send blood request email alert: %v", err)
		return 0
	}
	return sent
}

// OfferToDonate handles POST /api/requests/:id/offers so a signed-in volunteer can pledge to donate.
func (h *BloodRequestHandler) OfferToDonate(c *gin.Context) {
	ownerValue, exists := c.Get("userID")
	userID, validUser := ownerValue.(string)
	if !exists || !validUser || strings.TrimSpace(userID) == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Sign in before offering to donate"})
		return
	}
	userID = strings.TrimSpace(userID)

	offerRepo, ok := h.repo.(repositories.OfferBloodRequestRepository)
	if !ok {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Donor offers are not supported by this storage backend"})
		return
	}

	var payload struct {
		Note string `json:"note"`
	}
	if err := c.ShouldBindJSON(&payload); err != nil && !errors.Is(err, io.EOF) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid offer payload: " + err.Error()})
		return
	}
	note := strings.TrimSpace(payload.Note)
	if len(note) > 200 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Note must be 200 characters or fewer"})
		return
	}

	req, err := h.repo.FindByID(c.Request.Context(), c.Param("id"))
	if err != nil {
		h.respondToRequestMutationError(c, err)
		return
	}
	if req.Status != models.StatusOpen {
		c.JSON(http.StatusConflict, gin.H{"error": "Only open blood requests can accept donor offers"})
		return
	}

	var offer models.DonorOffer
	offer.UserID = userID
	offer.Note = note
	offer.OfferedAt = time.Now().UTC()

	if h.userRepo != nil {
		user, findErr := h.userRepo.FindByID(c.Request.Context(), userID)
		if findErr != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "Account details not found"})
			return
		}
		offer.Name = strings.TrimSpace(user.Name)
		offer.Phone = strings.TrimSpace(user.Phone)
		offer.BloodGroup = strings.TrimSpace(user.BloodGroup)
		offer.City = strings.TrimSpace(user.City)
	}

	if offer.Name == "" || offer.Phone == "" || offer.BloodGroup == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Complete your name, phone number, and blood group in My Account before offering to donate"})
		return
	}
	if !models.IsBloodCompatible(offer.BloodGroup, req.BloodGroup) {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": fmt.Sprintf("Your blood group (%s) is not compatible with this %s request", offer.BloodGroup, req.BloodGroup),
		})
		return
	}

	if err := offerRepo.AddOffer(c.Request.Context(), c.Param("id"), offer); err != nil {
		if errors.Is(err, repositories.ErrDuplicateOffer) {
			c.JSON(http.StatusConflict, gin.H{"error": "You have already offered to donate for this request"})
			return
		}
		h.respondToRequestMutationError(c, err)
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"message": "Your offer to donate has been shared with the requester",
		"offer":   offer,
	})
}

// CreateRequest is an alias for CreateBloodRequest.
func (h *BloodRequestHandler) CreateRequest(c *gin.Context) {
	h.CreateBloodRequest(c)
}

// ListBloodRequests handles GET /api/requests to retrieve all blood requests.
// Supports optional filtering by urgency/status and sorting (?sort=urgency).
func (h *BloodRequestHandler) ListBloodRequests(c *gin.Context) {
	requests, err := h.repo.List(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Failed to retrieve blood requests",
		})
		return
	}

	// Filter by urgency if requested
	urgencyFilter := strings.ToLower(strings.TrimSpace(c.Query("urgency")))
	if urgencyFilter != "" && models.IsValidUrgency(urgencyFilter) {
		filtered := make([]models.BloodRequest, 0)
		for _, r := range requests {
			if strings.EqualFold(r.Urgency, urgencyFilter) {
				filtered = append(filtered, r)
			}
		}
		requests = filtered
	}

	statusFilter := strings.ToLower(strings.TrimSpace(c.Query("status")))
	if statusFilter != "" && statusFilter != "all" && models.IsValidStatus(statusFilter) {
		filtered := make([]models.BloodRequest, 0)
		for _, r := range requests {
			if strings.EqualFold(r.Status, statusFilter) {
				filtered = append(filtered, r)
			}
		}
		requests = filtered
	}

	// Sort by urgency if requested (Critical > Urgent > Normal)
	sortParam := strings.ToLower(strings.TrimSpace(c.Query("sort")))
	if sortParam == "" {
		sortParam = strings.ToLower(strings.TrimSpace(c.Query("sortBy")))
	}

	if sortParam == "urgency" {
		urgencyWeight := func(u string) int {
			switch strings.ToLower(strings.TrimSpace(u)) {
			case models.UrgencyCritical:
				return 3
			case models.UrgencyUrgent:
				return 2
			default:
				return 1
			}
		}

		sort.SliceStable(requests, func(i, j int) bool {
			wi := urgencyWeight(requests[i].Urgency)
			wj := urgencyWeight(requests[j].Urgency)
			if wi != wj {
				return wi > wj // higher urgency first
			}
			return requests[i].CreatedAt.After(requests[j].CreatedAt)
		})
	}

	for i := range requests {
		requests[i].OwnerUserID = ""
	}
	c.JSON(http.StatusOK, requests)
}

// ListMyBloodRequests returns requests submitted by the authenticated account only.
func (h *BloodRequestHandler) ListMyBloodRequests(c *gin.Context) {
	ownerValue, exists := c.Get("userID")
	ownerID, validOwner := ownerValue.(string)
	if !exists || !validOwner || strings.TrimSpace(ownerID) == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Sign in to view your blood requests"})
		return
	}

	requests, err := h.repo.List(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to retrieve your blood requests"})
		return
	}

	mine := make([]models.BloodRequest, 0)
	for _, request := range requests {
		if request.OwnerUserID == ownerID {
			mine = append(mine, request)
		}
	}
	c.JSON(http.StatusOK, mine)
}

// ListRequests is an alias for ListBloodRequests.
func (h *BloodRequestHandler) ListRequests(c *gin.Context) {
	h.ListBloodRequests(c)
}

// GetBloodRequestByID handles GET /api/requests/:id to retrieve a specific blood request by ObjectID.
func (h *BloodRequestHandler) GetBloodRequestByID(c *gin.Context) {
	id := c.Param("id")

	req, err := h.repo.FindByID(c.Request.Context(), id)
	if err != nil {
		if errors.Is(err, repositories.ErrInvalidBloodRequestID) || errors.Is(err, repositories.ErrInvalidID) {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "Invalid blood request ID format",
			})
			return
		}
		if errors.Is(err, repositories.ErrBloodRequestNotFound) || errors.Is(err, repositories.ErrNotFound) {
			c.JSON(http.StatusNotFound, gin.H{
				"error": "Blood request not found",
			})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Failed to retrieve blood request",
		})
		return
	}

	req.OwnerUserID = ""
	c.JSON(http.StatusOK, req)
}

// GetRequestByID is an alias for GetBloodRequestByID.
func (h *BloodRequestHandler) GetRequestByID(c *gin.Context) {
	h.GetBloodRequestByID(c)
}

// UpdateBloodRequest handles PUT /api/requests/:id for editing an open request.
func (h *BloodRequestHandler) UpdateBloodRequest(c *gin.Context) {
	var req models.BloodRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request payload: " + err.Error()})
		return
	}
	if strings.TrimSpace(req.Urgency) == "" {
		req.Urgency = models.UrgencyNormal
	} else {
		req.Urgency = models.NormalizeUrgency(req.Urgency)
	}
	if req.BagsNeeded == 0 {
		req.BagsNeeded = 1
	}
	req.Status = ""
	if err := req.Validate(); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	ownerID, _ := c.Get("userID")
	ownedRepo, ok := h.repo.(repositories.OwnedBloodRequestRepository)
	if !ok {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Ownership checks are unavailable"})
		return
	}
	if err := ownedRepo.UpdateOwned(c.Request.Context(), c.Param("id"), ownerID.(string), &req); err != nil {
		h.respondToRequestMutationError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Blood request updated successfully"})
}

// UpdateBloodRequestStatus handles PATCH /api/requests/:id/status to fulfill an open request.
func (h *BloodRequestHandler) UpdateBloodRequestStatus(c *gin.Context) {
	var payload struct {
		Status string `json:"status"`
	}
	if err := c.ShouldBindJSON(&payload); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request payload: " + err.Error()})
		return
	}
	payload.Status = strings.ToLower(strings.TrimSpace(payload.Status))
	if payload.Status != models.StatusFulfilled {
		c.JSON(http.StatusBadRequest, gin.H{"error": "status must be fulfilled"})
		return
	}

	ownerID, _ := c.Get("userID")
	ownedRepo, ok := h.repo.(repositories.OwnedBloodRequestRepository)
	if !ok {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Ownership checks are unavailable"})
		return
	}
	if err := ownedRepo.UpdateStatusOwned(c.Request.Context(), c.Param("id"), ownerID.(string), payload.Status); err != nil {
		h.respondToRequestMutationError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Blood request marked as " + payload.Status})
}

// DeleteBloodRequest handles DELETE /api/requests/:id for the request owner.
func (h *BloodRequestHandler) DeleteBloodRequest(c *gin.Context) {
	ownerID, _ := c.Get("userID")
	ownedRepo, ok := h.repo.(repositories.OwnedBloodRequestRepository)
	if !ok {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Ownership checks are unavailable"})
		return
	}
	if err := ownedRepo.DeleteOwned(c.Request.Context(), c.Param("id"), ownerID.(string)); err != nil {
		switch {
		case errors.Is(err, repositories.ErrInvalidBloodRequestID):
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid blood request ID format"})
		case errors.Is(err, repositories.ErrBloodRequestNotFound):
			c.JSON(http.StatusNotFound, gin.H{"error": "Blood request not found"})
		case errors.Is(err, repositories.ErrBloodRequestForbidden):
			c.JSON(http.StatusForbidden, gin.H{"error": "Only the account that submitted this request can delete it"})
		case errors.Is(err, repositories.ErrBloodRequestNotDeletable):
			c.JSON(http.StatusConflict, gin.H{"error": "Only open or fulfilled requests can be deleted"})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete blood request"})
		}
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Blood request deleted successfully"})
}

func (h *BloodRequestHandler) respondToRequestMutationError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, repositories.ErrInvalidBloodRequestID):
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid blood request ID format"})
	case errors.Is(err, repositories.ErrBloodRequestNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "Blood request not found"})
	case errors.Is(err, repositories.ErrBloodRequestNotOpen):
		c.JSON(http.StatusConflict, gin.H{"error": "Only open requests can be edited or marked fulfilled"})
	case errors.Is(err, repositories.ErrBloodRequestForbidden):
		c.JSON(http.StatusForbidden, gin.H{"error": "Only the account that submitted this request can edit or close it"})
	case errors.Is(err, repositories.ErrInvalidBloodRequestStatus):
		c.JSON(http.StatusBadRequest, gin.H{"error": "status must be open or fulfilled"})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update blood request"})
	}
}
