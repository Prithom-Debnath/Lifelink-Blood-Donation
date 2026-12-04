package handlers

import (
	"net/http"
	"strings"
	"time"

	"lifelink/internal/models"
	"lifelink/internal/repositories"

	"github.com/gin-gonic/gin"
)

// StatsResponse summarizes live LifeLink network availability and request activity.
type StatsResponse struct {
	TotalDonors          int            `json:"total_donors"`
	AvailableDonors      int            `json:"available_donors"`
	EligibleDonors       int            `json:"eligible_donors"`
	RestingDonors        int            `json:"resting_donors"`
	TotalRequests        int            `json:"total_requests"`
	OpenRequests         int            `json:"open_requests"`
	CriticalOpenRequests int            `json:"critical_open_requests"`
	UrgentOpenRequests   int            `json:"urgent_open_requests"`
	FulfilledRequests    int            `json:"fulfilled_requests"`
	TotalOffers          int            `json:"total_offers"`
	BloodGroupCounts     map[string]int `json:"blood_group_counts"`
}

// StatsHandler serves live blood supply and request summary statistics.
type StatsHandler struct {
	donorRepo   repositories.DonorRepository
	requestRepo repositories.BloodRequestRepository
}

// NewStatsHandler creates a StatsHandler backed by the donor and request repositories.
func NewStatsHandler(donorRepo repositories.DonorRepository, requestRepo repositories.BloodRequestRepository) *StatsHandler {
	return &StatsHandler{
		donorRepo:   donorRepo,
		requestRepo: requestRepo,
	}
}

// GetStats handles GET /api/stats.
func (h *StatsHandler) GetStats(c *gin.Context) {
	stats := StatsResponse{
		BloodGroupCounts: map[string]int{
			"A+": 0, "A-": 0,
			"B+": 0, "B-": 0,
			"AB+": 0, "AB-": 0,
			"O+": 0, "O-": 0,
		},
	}

	now := time.Now().UTC()

	if h.donorRepo != nil {
		donors, err := h.donorRepo.List(c.Request.Context())
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to compute donor statistics"})
			return
		}
		stats.TotalDonors = len(donors)
		for _, donor := range donors {
			if !donor.Availability {
				continue
			}
			stats.AvailableDonors++
			cooldown, _, _ := donor.CooldownStatus(now)
			if cooldown {
				stats.RestingDonors++
			} else {
				stats.EligibleDonors++
			}
			if _, ok := stats.BloodGroupCounts[donor.BloodGroup]; ok {
				stats.BloodGroupCounts[donor.BloodGroup]++
			}
		}
	}

	if h.requestRepo != nil {
		requests, err := h.requestRepo.List(c.Request.Context())
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to compute request statistics"})
			return
		}
		stats.TotalRequests = len(requests)
		for _, req := range requests {
			stats.TotalOffers += len(req.Offers)
			status := strings.ToLower(strings.TrimSpace(req.Status))
			if status == models.StatusFulfilled {
				stats.FulfilledRequests++
				continue
			}
			stats.OpenRequests++
			switch strings.ToLower(strings.TrimSpace(req.Urgency)) {
			case models.UrgencyCritical:
				stats.CriticalOpenRequests++
			case models.UrgencyUrgent:
				stats.UrgentOpenRequests++
			}
		}
	}

	c.JSON(http.StatusOK, stats)
}
