package handlers

import (
	"errors"
	"net/http"
	"time"

	"lifelink/internal/config"
	"lifelink/internal/middleware"
	"lifelink/internal/models"
	"lifelink/internal/repositories"

	"github.com/gin-gonic/gin"
)

// AuthHandler provides HTTP handlers for user authentication and profile management.
type AuthHandler struct {
	userRepo    repositories.UserRepository
	donorRepo   repositories.DonorRepository
	requestRepo repositories.BloodRequestRepository
	cfg         *config.Config
	tokenLife   time.Duration
}

// NewAuthHandler creates a new AuthHandler with the provided repository and configuration.
func NewAuthHandler(userRepo repositories.UserRepository, cfg *config.Config) *AuthHandler {
	return &AuthHandler{
		userRepo:  userRepo,
		cfg:       cfg,
		tokenLife: 24 * time.Hour, // Standard time-limited session duration
	}
}

// Register handles POST /api/auth/register to create a new user account.
func (h *AuthHandler) Register(c *gin.Context) {
	var req models.RegisterRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Invalid request payload: " + err.Error(),
		})
		return
	}

	if err := req.Validate(); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": err.Error(),
		})
		return
	}

	// Securely hash plain-text password with bcrypt before storing
	hashedPassword, err := models.HashPassword(req.Password)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Failed to hash password",
		})
		return
	}

	user := &models.User{
		Name:         req.Name,
		Email:        req.Email,
		Phone:        req.Phone,
		BloodGroup:   req.BloodGroup,
		City:         req.City,
		ProfileImage: req.ProfileImage,
		Password:     hashedPassword,
	}

	if err := h.userRepo.Create(c.Request.Context(), user); err != nil {
		if errors.Is(err, repositories.ErrUserAlreadyExists) {
			c.JSON(http.StatusConflict, gin.H{
				"error": "A user with this email already exists",
			})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Failed to create user account",
		})
		return
	}

	// Sign a time-limited JWT login token using the configured JWT_SECRET
	token, err := middleware.GenerateToken(user.ID.Hex(), user.Email, h.cfg.JWTSecret, h.tokenLife)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Account created, but failed to generate authentication token",
		})
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"message": "User registered successfully",
		"token":   token,
		"user":    user,
	})
}

// Login handles POST /api/auth/login to authenticate an existing user.
func (h *AuthHandler) Login(c *gin.Context) {
	var req models.LoginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "Invalid request payload: " + err.Error(),
		})
		return
	}

	if err := req.Validate(); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": err.Error(),
		})
		return
	}

	user, err := h.userRepo.FindByEmail(c.Request.Context(), req.Email)
	if err != nil {
		if errors.Is(err, repositories.ErrUserNotFound) {
			c.JSON(http.StatusUnauthorized, gin.H{
				"error": "Invalid email or password",
			})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Failed to verify credentials",
		})
		return
	}

	// Verify password hash with bcrypt
	if !models.CheckPasswordHash(req.Password, user.Password) {
		c.JSON(http.StatusUnauthorized, gin.H{
			"error": "Invalid email or password",
		})
		return
	}

	// Sign a time-limited JWT login token
	token, err := middleware.GenerateToken(user.ID.Hex(), user.Email, h.cfg.JWTSecret, h.tokenLife)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Failed to generate authentication token",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "Login successful",
		"token":   token,
		"user":    user,
	})
}

// UpdateMe handles PUT /api/auth/me to update donor details on the signed-in account.
func (h *AuthHandler) UpdateMe(c *gin.Context) {
	userIDValue, exists := c.Get("userID")
	userID, ok := userIDValue.(string)
	if !exists || !ok || userID == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "User authentication context missing"})
		return
	}

	var details models.UpdateAccountDetailsRequest
	if err := c.ShouldBindJSON(&details); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request payload: " + err.Error()})
		return
	}
	if err := details.Validate(); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := h.userRepo.UpdateAccountDetails(c.Request.Context(), userID, &details); err != nil {
		if errors.Is(err, repositories.ErrUserNotFound) || errors.Is(err, repositories.ErrInvalidUserID) {
			c.JSON(http.StatusNotFound, gin.H{"error": "User account not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update account details"})
		return
	}
	user, err := h.userRepo.FindByID(c.Request.Context(), userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Account details were saved but could not be reloaded"})
		return
	}
	c.JSON(http.StatusOK, user)
}

// GetMe handles protected GET /api/auth/me to return the profile of the signed-in user.
func (h *AuthHandler) GetMe(c *gin.Context) {
	userIDVal, exists := c.Get("userID")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{
			"error": "User authentication context missing",
		})
		return
	}

	userID, ok := userIDVal.(string)
	if !ok || userID == "" {
		c.JSON(http.StatusUnauthorized, gin.H{
			"error": "Invalid user identity",
		})
		return
	}

	user, err := h.userRepo.FindByID(c.Request.Context(), userID)
	if err != nil {
		if errors.Is(err, repositories.ErrUserNotFound) || errors.Is(err, repositories.ErrInvalidUserID) {
			c.JSON(http.StatusNotFound, gin.H{
				"error": "User account not found",
			})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Failed to retrieve user profile",
		})
		return
	}

	c.JSON(http.StatusOK, user)
}

// WithCleanupRepos attaches donor and blood request repositories for cascading account deletion.
func (h *AuthHandler) WithCleanupRepos(donorRepo repositories.DonorRepository, requestRepo repositories.BloodRequestRepository) *AuthHandler {
	h.donorRepo = donorRepo
	h.requestRepo = requestRepo
	return h
}

// DeleteMe handles DELETE /api/auth/me after verifying the user's password.
// It permanently removes the account along with all donor profiles, blood requests, and donor offers created by it.
func (h *AuthHandler) DeleteMe(c *gin.Context) {
	userIDVal, exists := c.Get("userID")
	userID, ok := userIDVal.(string)
	if !exists || !ok || userID == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "User authentication context missing"})
		return
	}

	var payload struct {
		Password string `json:"password"`
	}
	if err := c.ShouldBindJSON(&payload); err != nil || payload.Password == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Enter your account password to confirm deletion"})
		return
	}

	user, err := h.userRepo.FindByID(c.Request.Context(), userID)
	if err != nil {
		if errors.Is(err, repositories.ErrUserNotFound) || errors.Is(err, repositories.ErrInvalidUserID) {
			c.JSON(http.StatusNotFound, gin.H{"error": "User account not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify account"})
		return
	}

	if !models.CheckPasswordHash(payload.Password, user.Password) {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Incorrect password. Account was not deleted."})
		return
	}

	deletableRepo, ok := h.userRepo.(repositories.DeletableUserRepository)
	if !ok {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Account deletion is unavailable"})
		return
	}

	if h.donorRepo != nil {
		if cleaner, ok := h.donorRepo.(repositories.OwnerCleanupDonorRepository); ok {
			if err := cleaner.DeleteAllByOwner(c.Request.Context(), userID); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to remove donor profiles for this account"})
				return
			}
		}
	}

	if h.requestRepo != nil {
		if cleaner, ok := h.requestRepo.(repositories.OwnerCleanupBloodRequestRepository); ok {
			if err := cleaner.DeleteAllByOwner(c.Request.Context(), userID); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to remove blood requests for this account"})
				return
			}
			if err := cleaner.RemoveOffersByUser(c.Request.Context(), userID); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to remove donor offers for this account"})
				return
			}
		}
	}

	if err := deletableRepo.DeleteByID(c.Request.Context(), userID); err != nil {
		if errors.Is(err, repositories.ErrUserNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "User account not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete user account"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "Your account and all associated donor profiles, blood requests, and offers have been permanently deleted.",
	})
}
