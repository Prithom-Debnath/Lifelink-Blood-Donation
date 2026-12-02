package handlers_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"lifelink/internal/config"
	"lifelink/internal/models"
	"lifelink/internal/repositories"
	"lifelink/internal/routes"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// mockDonorRepo is an in-memory mock implementation of repositories.DonorRepository for fast handler tests.
type mockDonorRepo struct {
	mu      sync.RWMutex
	donors  map[string]models.Donor
	listErr error
}

func newMockDonorRepo() *mockDonorRepo {
	return &mockDonorRepo{
		donors: make(map[string]models.Donor),
	}
}

func (m *mockDonorRepo) Create(ctx context.Context, donor *models.Donor) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if donor.ID.IsZero() {
		donor.ID = bson.NewObjectID()
	}
	now := time.Now().UTC()
	donor.CreatedAt = now
	donor.UpdatedAt = now
	m.donors[donor.ID.Hex()] = *donor
	return nil
}

func (m *mockDonorRepo) List(ctx context.Context) ([]models.Donor, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if m.listErr != nil {
		return nil, m.listErr
	}

	list := make([]models.Donor, 0, len(m.donors))
	for _, d := range m.donors {
		list = append(list, d)
	}
	return list, nil
}

func (m *mockDonorRepo) ClaimLegacyByEmail(ctx context.Context, email, ownerUserID string) error {
	normalizedEmail := strings.ToLower(strings.TrimSpace(email))
	if normalizedEmail == "" || ownerUserID == "" {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, donor := range m.donors {
		if donor.OwnerUserID == "" && strings.ToLower(strings.TrimSpace(donor.Email)) == normalizedEmail {
			donor.OwnerUserID = ownerUserID
			donor.UpdatedAt = time.Now().UTC()
			m.donors[id] = donor
		}
	}
	return nil
}

func (m *mockDonorRepo) FindByID(ctx context.Context, id string) (*models.Donor, error) {
	if _, err := bson.ObjectIDFromHex(id); err != nil {
		return nil, repositories.ErrInvalidID
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	donor, exists := m.donors[id]
	if !exists {
		return nil, repositories.ErrNotFound
	}
	return &donor, nil
}

func (m *mockDonorRepo) Update(ctx context.Context, id string, donor *models.Donor) error {
	if _, err := bson.ObjectIDFromHex(id); err != nil {
		return repositories.ErrInvalidID
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	existing, exists := m.donors[id]
	if !exists {
		return repositories.ErrNotFound
	}

	donor.ID = existing.ID
	donor.OwnerUserID = existing.OwnerUserID
	donor.CreatedAt = existing.CreatedAt
	donor.UpdatedAt = time.Now().UTC()
	if donor.DonationHistory == nil {
		donor.DonationHistory = existing.DonationHistory
	}
	m.donors[id] = *donor
	return nil
}

func (m *mockDonorRepo) UpdateOwned(ctx context.Context, id, ownerUserID string, donor *models.Donor) error {
	existing, err := m.FindByID(ctx, id)
	if err != nil {
		return err
	}
	if existing.OwnerUserID != ownerUserID {
		return repositories.ErrDonorForbidden
	}
	return m.Update(ctx, id, donor)
}

func (m *mockDonorRepo) RecordDonation(ctx context.Context, id string, donation models.DonationRecord) error {
	if _, err := bson.ObjectIDFromHex(id); err != nil {
		return repositories.ErrInvalidID
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	donor, exists := m.donors[id]
	if !exists {
		return repositories.ErrNotFound
	}
	for _, existing := range donor.DonationHistory {
		if existing.DonationDate.Equal(donation.DonationDate) {
			return repositories.ErrDuplicateDonationDate
		}
	}
	donation.RecordedAt = time.Now().UTC()
	donor.DonationHistory = append(donor.DonationHistory, donation)
	donor.UpdatedAt = donation.RecordedAt
	m.donors[id] = donor
	return nil
}

func (m *mockDonorRepo) RecordDonationOwned(ctx context.Context, id, ownerUserID string, donation models.DonationRecord) error {
	existing, err := m.FindByID(ctx, id)
	if err != nil {
		return err
	}
	if existing.OwnerUserID != ownerUserID {
		return repositories.ErrDonorForbidden
	}
	return m.RecordDonation(ctx, id, donation)
}

func (m *mockDonorRepo) Delete(ctx context.Context, id string) error {
	if _, err := bson.ObjectIDFromHex(id); err != nil {
		return repositories.ErrInvalidID
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.donors[id]; !exists {
		return repositories.ErrNotFound
	}
	delete(m.donors, id)
	return nil
}

func (m *mockDonorRepo) DeleteOwned(ctx context.Context, id, ownerUserID string) error {
	existing, err := m.FindByID(ctx, id)
	if err != nil {
		return err
	}
	if existing.OwnerUserID != ownerUserID {
		return repositories.ErrDonorForbidden
	}
	return m.Delete(ctx, id)
}

func setupTestRouter(repo repositories.DonorRepository) http.Handler {
	cfg := &config.Config{
		Port:      "8080",
		AppEnv:    "test",
		JWTSecret: testJWTSecret,
	}
	return routes.SetupRouter(cfg, repo, nil, nil)
}

func TestDonorEndpoints_CRUD(t *testing.T) {
	repo := newMockDonorRepo()
	router := setupTestRouter(repo)

	// 1. Test POST /api/donors (Success: 201 Created)
	payload := []byte(`{
		"owner_user_id": "60d5ec49f1b24b2b8c8e5678",
		"name": "Nusrat Jahan",
		"email": "nusrat@example.com",
		"phone": "+8801819000000",
		"blood_group": "AB+",
		"city": "Dhaka",
		"availability": true
	}`)

	req, _ := http.NewRequest(http.MethodPost, "/api/donors", bytes.NewBuffer(payload))
	req.Header.Set("Content-Type", "application/json")
	setTestAuthorization(t, req)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusCreated {
		t.Fatalf("Expected status 201 on POST, got %d. Body: %s", w.Code, w.Body.String())
	}

	var created models.Donor
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil {
		t.Fatalf("Failed to parse created donor JSON: %v", err)
	}
	if created.ID.IsZero() || created.Name != "Nusrat Jahan" {
		t.Errorf("Created donor data mismatch: %+v", created)
	}
	if created.OwnerUserID != testUserID {
		t.Errorf("Expected authenticated user %s to own donor, got %s", testUserID, created.OwnerUserID)
	}

	donorID := created.ID.Hex()

	// 2. Test POST /api/donors (Bad Request: 400 on invalid JSON)
	badReq, _ := http.NewRequest(http.MethodPost, "/api/donors", bytes.NewBufferString("{invalid-json"))
	badReq.Header.Set("Content-Type", "application/json")
	setTestAuthorization(t, badReq)
	wBad := httptest.NewRecorder()
	router.ServeHTTP(wBad, badReq)
	if wBad.Code != http.StatusBadRequest {
		t.Errorf("Expected status 400 on malformed JSON, got %d", wBad.Code)
	}

	// 3. Test GET /api/donors (Success: 200 OK)
	reqList, _ := http.NewRequest(http.MethodGet, "/api/donors", nil)
	wList := httptest.NewRecorder()
	router.ServeHTTP(wList, reqList)

	if wList.Code != http.StatusOK {
		t.Fatalf("Expected status 200 on GET /api/donors, got %d", wList.Code)
	}

	var donors []models.Donor
	if err := json.Unmarshal(wList.Body.Bytes(), &donors); err != nil {
		t.Fatalf("Failed to decode donors list: %v", err)
	}
	if len(donors) != 1 {
		t.Errorf("Expected 1 donor in list, got %d", len(donors))
	}

	// 4. Test GET /api/donors/:id (Success: 200 OK)
	reqGet, _ := http.NewRequest(http.MethodGet, "/api/donors/"+donorID, nil)
	wGet := httptest.NewRecorder()
	router.ServeHTTP(wGet, reqGet)

	if wGet.Code != http.StatusOK {
		t.Fatalf("Expected status 200 on GET /api/donors/:id, got %d", wGet.Code)
	}

	var fetched models.Donor
	json.Unmarshal(wGet.Body.Bytes(), &fetched)
	if fetched.Email != "nusrat@example.com" {
		t.Errorf("Expected email nusrat@example.com, got %s", fetched.Email)
	}

	// 5. Test GET /api/donors/:id (Bad Request: 400 on invalid ObjectID format)
	reqInvalidID, _ := http.NewRequest(http.MethodGet, "/api/donors/invalid-hex-id", nil)
	wInvalidID := httptest.NewRecorder()
	router.ServeHTTP(wInvalidID, reqInvalidID)
	if wInvalidID.Code != http.StatusBadRequest {
		t.Errorf("Expected status 400 on invalid ID, got %d", wInvalidID.Code)
	}

	// 6. Test GET /api/donors/:id (Not Found: 404 on missing record)
	nonExistentHex := bson.NewObjectID().Hex()
	reqNotFound, _ := http.NewRequest(http.MethodGet, "/api/donors/"+nonExistentHex, nil)
	wNotFound := httptest.NewRecorder()
	router.ServeHTTP(wNotFound, reqNotFound)
	if wNotFound.Code != http.StatusNotFound {
		t.Errorf("Expected status 404 on missing donor, got %d", wNotFound.Code)
	}

	// 7. Test PUT /api/donors/:id (Success: 200 OK)
	updatePayload := []byte(`{
		"name": "Nusrat Jahan Chowdhury",
		"email": "nusrat.c@example.com",
		"phone": "+8801819000000",
		"blood_group": "AB+",
		"city": "Sylhet",
		"availability": false
	}`)
	reqPut, _ := http.NewRequest(http.MethodPut, "/api/donors/"+donorID, bytes.NewBuffer(updatePayload))
	reqPut.Header.Set("Content-Type", "application/json")
	setTestAuthorization(t, reqPut)
	wPut := httptest.NewRecorder()
	router.ServeHTTP(wPut, reqPut)

	if wPut.Code != http.StatusOK {
		t.Fatalf("Expected status 200 on PUT, got %d. Body: %s", wPut.Code, wPut.Body.String())
	}

	var updated models.Donor
	json.Unmarshal(wPut.Body.Bytes(), &updated)
	if updated.City != "Sylhet" || updated.Availability != false {
		t.Errorf("Update data mismatch: %+v", updated)
	}

	otherOwnerUpdate, _ := http.NewRequest(http.MethodPut, "/api/donors/"+donorID, bytes.NewBuffer(updatePayload))
	otherOwnerUpdate.Header.Set("Content-Type", "application/json")
	setTestAuthorizationAs(t, otherOwnerUpdate, "60d5ec49f1b24b2b8c8e5678")
	wOtherOwnerUpdate := httptest.NewRecorder()
	router.ServeHTTP(wOtherOwnerUpdate, otherOwnerUpdate)
	if wOtherOwnerUpdate.Code != http.StatusForbidden {
		t.Errorf("Expected status 403 when another account updates donor, got %d", wOtherOwnerUpdate.Code)
	}

	// 8. Test PUT /api/donors/:id (Not Found: 404 on missing record)
	reqPutNotFound, _ := http.NewRequest(http.MethodPut, "/api/donors/"+nonExistentHex, bytes.NewBuffer(updatePayload))
	reqPutNotFound.Header.Set("Content-Type", "application/json")
	setTestAuthorization(t, reqPutNotFound)
	wPutNotFound := httptest.NewRecorder()
	router.ServeHTTP(wPutNotFound, reqPutNotFound)
	if wPutNotFound.Code != http.StatusNotFound {
		t.Errorf("Expected status 404 on PUT missing donor, got %d", wPutNotFound.Code)
	}

	// 9. Test DELETE /api/donors/:id (Success: 200 OK)
	reqDelete, _ := http.NewRequest(http.MethodDelete, "/api/donors/"+donorID, nil)
	setTestAuthorization(t, reqDelete)
	otherOwnerDelete, _ := http.NewRequest(http.MethodDelete, "/api/donors/"+donorID, nil)
	setTestAuthorizationAs(t, otherOwnerDelete, "60d5ec49f1b24b2b8c8e5678")
	wOtherOwnerDelete := httptest.NewRecorder()
	router.ServeHTTP(wOtherOwnerDelete, otherOwnerDelete)
	if wOtherOwnerDelete.Code != http.StatusForbidden {
		t.Errorf("Expected status 403 when another account deletes donor, got %d", wOtherOwnerDelete.Code)
	}
	wDelete := httptest.NewRecorder()
	router.ServeHTTP(wDelete, reqDelete)

	if wDelete.Code != http.StatusOK {
		t.Fatalf("Expected status 200 on DELETE, got %d. Body: %s", wDelete.Code, wDelete.Body.String())
	}

	// 10. Test DELETE /api/donors/:id (Not Found: 404 after deletion)
	reqDeleteAgain, _ := http.NewRequest(http.MethodDelete, "/api/donors/"+donorID, nil)
	setTestAuthorization(t, reqDeleteAgain)
	wDeleteAgain := httptest.NewRecorder()
	router.ServeHTTP(wDeleteAgain, reqDeleteAgain)

	if wDeleteAgain.Code != http.StatusNotFound {
		t.Errorf("Expected status 404 on deleting already deleted donor, got %d", wDeleteAgain.Code)
	}
}

func TestDonorSubmitAndUnsubmitUsesSignedInAccountDetails(t *testing.T) {
	repo := newMockDonorRepo()
	userID, err := bson.ObjectIDFromHex(testUserID)
	if err != nil {
		t.Fatal(err)
	}
	userRepo := newMockUserRepo()
	account := &models.User{
		ID: userID, Name: "Account Donor", Email: "test@example.com",
		Phone: "+8801712345678", BloodGroup: "B+", City: "Uttara, Dhaka",
	}
	if err := userRepo.Create(context.Background(), account); err != nil {
		t.Fatalf("Failed to create account fixture: %v", err)
	}
	cfg := &config.Config{Port: "8080", AppEnv: "test", JWTSecret: testJWTSecret}
	router := routes.SetupRouter(cfg, repo, nil, userRepo)

	toggle := func(availability bool) {
		t.Helper()
		payload := []byte(`{"availability":true,"name":"Spoofed Name","email":"other@example.com"}`)
		if !availability {
			payload = []byte(`{"availability":false}`)
		}
		req := httptest.NewRequest(http.MethodPut, "/api/donors/mine", bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		setTestAuthorization(t, req)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("Expected donor submit status 200, got %d. Body: %s", w.Code, w.Body.String())
		}
	}

	readDirectory := func() []models.Donor {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/donors", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("Expected donor directory status 200, got %d", w.Code)
		}
		var donors []models.Donor
		if err := json.Unmarshal(w.Body.Bytes(), &donors); err != nil {
			t.Fatalf("Failed to decode donor directory: %v", err)
		}
		return donors
	}

	toggle(true)
	donors := readDirectory()
	if len(donors) != 1 {
		t.Fatalf("Expected submitted account to appear once, got %d donors", len(donors))
	}
	if donors[0].Name != account.Name || donors[0].Email != account.Email || donors[0].Phone != account.Phone ||
		donors[0].BloodGroup != account.BloodGroup || donors[0].City != account.City {
		t.Fatalf("Donor listing did not use the signed-in account information: %+v", donors[0])
	}

	toggle(false)
	if donors := readDirectory(); len(donors) != 0 {
		t.Fatalf("Expected unsubmitted donor to disappear from directory, got %d donors", len(donors))
	}
	mineReq := httptest.NewRequest(http.MethodGet, "/api/donors/mine", nil)
	setTestAuthorization(t, mineReq)
	mineW := httptest.NewRecorder()
	router.ServeHTTP(mineW, mineReq)
	var mine []models.Donor
	if err := json.Unmarshal(mineW.Body.Bytes(), &mine); err != nil || len(mine) != 1 || mine[0].Availability {
		t.Fatalf("Expected unsubmitted donor profile to remain private in the account, got %+v (error %v)", mine, err)
	}

	toggle(true)
	if donors := readDirectory(); len(donors) != 1 {
		t.Fatalf("Expected donor to reappear after resubmitting, got %d donors", len(donors))
	}
}

func TestDonorDirectoryShowsAvailableAndOwnerCanSeePausedProfile(t *testing.T) {
	repo := newMockDonorRepo()
	profiles := []models.Donor{
		{Name: "My Available Profile", Email: "active@example.com", Phone: "+8801700000001", BloodGroup: "A+", City: "Dhaka", Availability: true, OwnerUserID: testUserID, DonationHistory: []models.DonationRecord{{Location: "City Hospital"}}},
		{Name: "My Paused Profile", Email: "paused@example.com", Phone: "+8801700000002", BloodGroup: "B+", City: "Dhaka", Availability: false, OwnerUserID: testUserID},
		{Name: "Other Available Profile", Email: "other@example.com", Phone: "+8801700000003", BloodGroup: "O+", City: "Dhaka", Availability: true, OwnerUserID: "60d5ec49f1b24b2b8c8e5678"},
		{Name: "Other Paused Profile", Email: "other-paused@example.com", Phone: "+8801700000004", BloodGroup: "O-", City: "Dhaka", Availability: false, OwnerUserID: "60d5ec49f1b24b2b8c8e5678"},
	}
	for i := range profiles {
		if err := repo.Create(context.Background(), &profiles[i]); err != nil {
			t.Fatalf("Failed to create donor fixture: %v", err)
		}
	}
	router := setupTestRouter(repo)

	publicReq := httptest.NewRequest(http.MethodGet, "/api/donors", nil)
	publicW := httptest.NewRecorder()
	router.ServeHTTP(publicW, publicReq)
	if publicW.Code != http.StatusOK {
		t.Fatalf("Expected public donor directory status 200, got %d", publicW.Code)
	}
	var publicDonors []models.Donor
	if err := json.Unmarshal(publicW.Body.Bytes(), &publicDonors); err != nil {
		t.Fatalf("Failed to decode public donors: %v", err)
	}
	if len(publicDonors) != 2 {
		t.Fatalf("Expected only 2 available public donors, got %d", len(publicDonors))
	}
	for _, donor := range publicDonors {
		if !donor.Availability {
			t.Errorf("Unavailable donor %q appeared in the public directory", donor.Name)
		}
		if donor.OwnerUserID != "" || len(donor.DonationHistory) != 0 {
			t.Errorf("Public donor directory exposed private ownership or donation history: %+v", donor)
		}
	}

	mineReq := httptest.NewRequest(http.MethodGet, "/api/donors/mine", nil)
	setTestAuthorization(t, mineReq)
	mineW := httptest.NewRecorder()
	router.ServeHTTP(mineW, mineReq)
	if mineW.Code != http.StatusOK {
		t.Fatalf("Expected owner donor list status 200, got %d. Body: %s", mineW.Code, mineW.Body.String())
	}
	var myDonors []models.Donor
	if err := json.Unmarshal(mineW.Body.Bytes(), &myDonors); err != nil {
		t.Fatalf("Failed to decode owner's donors: %v", err)
	}
	if len(myDonors) != 2 {
		t.Fatalf("Expected owner to see both of their profiles, got %d", len(myDonors))
	}
	foundPaused := false
	for _, donor := range myDonors {
		if donor.OwnerUserID != testUserID {
			t.Errorf("Owner list returned another account's profile: %q", donor.Name)
		}
		if donor.Name == "My Paused Profile" {
			foundPaused = true
			if donor.Availability {
				t.Error("Expected paused profile to remain unavailable in owner's list")
			}
		}
	}
	if !foundPaused {
		t.Error("Owner list did not include the paused donor profile")
	}
}

func TestListMyDonorsClaimsLegacyProfileByAuthenticatedEmailAndCanPauseAndResume(t *testing.T) {
	repo := newMockDonorRepo()
	legacy := models.Donor{
		ID: bson.NewObjectID(), Name: "Legacy Donor", Email: " Test@Example.com ",
		Phone: "+8801700000001", BloodGroup: "A+", City: "Dhaka", Availability: true,
	}
	unrelated := models.Donor{
		ID: bson.NewObjectID(), Name: "Unrelated Donor", Email: "someone@example.com",
		Phone: "+8801700000002", BloodGroup: "B+", City: "Dhaka", Availability: true,
	}
	otherOwner := models.Donor{
		ID: bson.NewObjectID(), Name: "Other Owner", Email: "test@example.com",
		Phone: "+8801700000003", BloodGroup: "O+", City: "Dhaka", Availability: true,
		OwnerUserID: "60d5ec49f1b24b2b8c8e5678",
	}
	for _, donor := range []*models.Donor{&legacy, &unrelated, &otherOwner} {
		if err := repo.Create(context.Background(), donor); err != nil {
			t.Fatalf("Failed to create donor fixture: %v", err)
		}
	}

	router := setupTestRouter(repo)
	mineReq := httptest.NewRequest(http.MethodGet, "/api/donors/mine", nil)
	setTestAuthorization(t, mineReq)
	mineW := httptest.NewRecorder()
	router.ServeHTTP(mineW, mineReq)
	if mineW.Code != http.StatusOK {
		t.Fatalf("Expected status 200, got %d. Body: %s", mineW.Code, mineW.Body.String())
	}
	var mine []models.Donor
	if err := json.Unmarshal(mineW.Body.Bytes(), &mine); err != nil {
		t.Fatalf("Failed to decode donor list: %v", err)
	}
	if len(mine) != 1 || mine[0].ID != legacy.ID || mine[0].OwnerUserID != testUserID {
		t.Fatalf("Expected only the matching legacy profile to be linked to this account, got %+v", mine)
	}

	update := func(available bool) {
		t.Helper()
		payload, _ := json.Marshal(map[string]any{
			"name": "Legacy Donor", "email": "test@example.com", "phone": "+8801700000001",
			"blood_group": "A+", "city": "Dhaka", "availability": available,
		})
		request := httptest.NewRequest(http.MethodPut, "/api/donors/"+legacy.ID.Hex(), bytes.NewReader(payload))
		request.Header.Set("Content-Type", "application/json")
		setTestAuthorization(t, request)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("Expected owner update status 200, got %d. Body: %s", response.Code, response.Body.String())
		}
	}
	update(false)
	paused, err := repo.FindByID(context.Background(), legacy.ID.Hex())
	if err != nil || paused.Availability {
		t.Fatalf("Expected donor to be paused and hidden, got profile %+v, error %v", paused, err)
	}
	update(true)
	resumed, err := repo.FindByID(context.Background(), legacy.ID.Hex())
	if err != nil || !resumed.Availability {
		t.Fatalf("Expected donor to be available again, got profile %+v, error %v", resumed, err)
	}
}

func TestDonorEndpoints_Validation(t *testing.T) {
	repo := newMockDonorRepo()
	router := setupTestRouter(repo)

	// Helper function to test POST /api/donors validation errors
	testPostValidation := func(t *testing.T, payload string, expectedError string) {
		req, _ := http.NewRequest(http.MethodPost, "/api/donors", bytes.NewBufferString(payload))
		req.Header.Set("Content-Type", "application/json")
		setTestAuthorization(t, req)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("Expected status 400 Bad Request, got %d. Body: %s", w.Code, w.Body.String())
		}

		var resp map[string]string
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("Failed to decode JSON response: %v", err)
		}
		if resp["error"] != expectedError {
			t.Errorf("Expected error '%s', got '%s'", expectedError, resp["error"])
		}
	}

	// 1. Missing name
	testPostValidation(t, `{
		"name": "",
		"email": "user@example.com",
		"phone": "+8801700000000",
		"blood_group": "A+",
		"city": "Dhaka"
	}`, "name is required")

	// 2. Missing email
	testPostValidation(t, `{
		"name": "User One",
		"email": "   ",
		"phone": "+8801700000000",
		"blood_group": "A+",
		"city": "Dhaka"
	}`, "email is required")

	// 3. Invalid email format
	testPostValidation(t, `{
		"name": "User One",
		"email": "invalid-email-format",
		"phone": "+8801700000000",
		"blood_group": "A+",
		"city": "Dhaka"
	}`, "invalid email format")

	// 4. Missing phone
	testPostValidation(t, `{
		"name": "User One",
		"email": "user@example.com",
		"phone": "",
		"blood_group": "A+",
		"city": "Dhaka"
	}`, "phone is required")

	// 5. Missing blood group
	testPostValidation(t, `{
		"name": "User One",
		"email": "user@example.com",
		"phone": "+8801700000000",
		"blood_group": "",
		"city": "Dhaka"
	}`, "blood_group is required")

	// 6. Unsupported blood group
	testPostValidation(t, `{
		"name": "User One",
		"email": "user@example.com",
		"phone": "+8801700000000",
		"blood_group": "X+",
		"city": "Dhaka"
	}`, "invalid blood group: must be one of A+, A-, B+, B-, AB+, AB-, O+, O-")

	// 7. Missing city
	testPostValidation(t, `{
		"name": "User One",
		"email": "user@example.com",
		"phone": "+8801700000000",
		"blood_group": "A+",
		"city": ""
	}`, "city is required")

	// 8. PUT /api/donors/:id validation - update with invalid email
	// First insert a donor
	d := &models.Donor{
		Name:         "Valid Donor",
		Email:        "valid@example.com",
		Phone:        "+8801711223344",
		BloodGroup:   "B+",
		City:         "Dhaka",
		Availability: true,
	}
	_ = repo.Create(context.Background(), d)
	idHex := d.ID.Hex()

	putReq, _ := http.NewRequest(http.MethodPut, "/api/donors/"+idHex, bytes.NewBufferString(`{
		"name": "Valid Donor",
		"email": "bad-email",
		"phone": "+8801711223344",
		"blood_group": "B+",
		"city": "Dhaka"
	}`))
	putReq.Header.Set("Content-Type", "application/json")
	setTestAuthorization(t, putReq)
	wPut := httptest.NewRecorder()
	router.ServeHTTP(wPut, putReq)

	if wPut.Code != http.StatusBadRequest {
		t.Errorf("Expected status 400 on PUT with invalid email, got %d", wPut.Code)
	}

	// 9. PUT /api/donors/:id validation - update with unsupported blood group
	putReqBG, _ := http.NewRequest(http.MethodPut, "/api/donors/"+idHex, bytes.NewBufferString(`{
		"name": "Valid Donor",
		"email": "valid@example.com",
		"phone": "+8801711223344",
		"blood_group": "INVALID_BG",
		"city": "Dhaka"
	}`))
	putReqBG.Header.Set("Content-Type", "application/json")
	setTestAuthorization(t, putReqBG)
	wPutBG := httptest.NewRecorder()
	router.ServeHTTP(wPutBG, putReqBG)

	if wPutBG.Code != http.StatusBadRequest {
		t.Errorf("Expected status 400 on PUT with invalid blood group, got %d", wPutBG.Code)
	}
}
