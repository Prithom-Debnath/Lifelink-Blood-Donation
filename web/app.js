/**
 * LifeLink — Simple, Beginner-Friendly Browser JavaScript
 * Communicates with the Go backend via standard fetch() API.
 * Demonstrates:
 * 1. User Account Flow (Registration, Login, Token Management, Profile View)
 * 2. Volunteer Blood Donor Management & Registration
 * 3. Blood Request Creation & Listing with Urgency Levels
 * 4. Emergency Compatibility Matching by Typed Location
 * 5. Text-based location search without external map services
 */

const TOKEN_KEY = 'lifelink_jwt_token';
const THEME_KEY = 'lifelink_theme';

function applyTheme(theme) {
  const mode = theme === 'dark' ? 'dark' : 'light';
  document.body.setAttribute('data-theme', mode);
  localStorage.setItem(THEME_KEY, mode);
  const btn = document.getElementById('theme-toggle-btn');
  if (btn) {
    btn.textContent = mode === 'dark' ? '☀️ Light' : '🌙 Dark';
    btn.setAttribute('aria-pressed', String(mode === 'dark'));
  }
}

function initThemeToggle() {
  const saved = localStorage.getItem(THEME_KEY);
  const prefersDark = window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches;
  applyTheme(saved || (prefersDark ? 'dark' : 'light'));
  const btn = document.getElementById('theme-toggle-btn');
  if (btn) {
    btn.addEventListener('click', () => {
      const current = document.body.getAttribute('data-theme') === 'dark' ? 'dark' : 'light';
      applyTheme(current === 'dark' ? 'light' : 'dark');
    });
  }
}
let currentUser = null;
let donorRecords = [];
let requestRecords = [];
let currentAppRoute = 'find-donors';
let currentAppPage = 'find-donors';
let matchSearchCoords = null;
let donorPinCoords = null;
let requestPinCoords = null;
let matchMap = null;
let matchMapLayer = null;

// Helper: Escape HTML characters to prevent XSS when inserting dynamic text into the DOM
function escapeHTML(str) {
  if (str === null || str === undefined) return '';
  return String(str)
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#039;');
}

// Helper: Show feedback message (success or error) in a specific container
function showFeedback(elementId, message, isError) {
  const el = document.getElementById(elementId);
  if (!el) return;
  el.textContent = message;
  el.className = isError ? 'feedback-msg error' : 'feedback-msg success';
  el.style.display = 'block';

  // Automatically clear message after 6 seconds
  setTimeout(() => {
    el.style.display = 'none';
  }, 6000);
}

async function readAPIResponse(response, fallbackMessage) {
  const contentType = response.headers.get('content-type') || '';
  if (!contentType.toLowerCase().includes('application/json')) {
    await response.text();
    if (response.status === 404) {
      throw new Error('The running server is missing this updated route. Stop it with Ctrl+C, restart it with your usual command, then refresh the page with Ctrl+F5.');
    }
    throw new Error(fallbackMessage + ' The server returned HTTP ' + response.status + ' without JSON.');
  }
  try {
    return await response.json();
  } catch {
    throw new Error(fallbackMessage + ' The server returned an unreadable response.');
  }
}

// Helper: JWT token retrieval, storage, and removal
function getToken() {
  return localStorage.getItem(TOKEN_KEY);
}

function setToken(token) {
  if (token) {
    localStorage.setItem(TOKEN_KEY, token);
  }
}

function clearToken() {
  localStorage.removeItem(TOKEN_KEY);
}

// -------------------------------------------------------------
// 2. USER ACCOUNT FLOW (REGISTER, LOGIN, PROFILE, LOGOUT)
// -------------------------------------------------------------

function animatePageEntry(element) {
  element.classList.remove('page-enter');
  void element.offsetWidth;
  element.classList.add('page-enter');
  element.addEventListener('animationend', () => {
    element.classList.remove('page-enter');
  }, { once: true });
}

function updateAppPageFromHash() {
  const requestedRoute = window.location.hash.slice(1) || 'sign-in';
  const navigationLinks = Array.from(document.querySelectorAll('#top-navigation [data-page-route]'));
  const selectedLink = navigationLinks.find((link) => link.dataset.pageRoute === requestedRoute)
    || navigationLinks.find((link) => link.dataset.pageRoute === 'sign-in');
  if (!selectedLink) return;

  const routeChanged = selectedLink.dataset.pageRoute !== currentAppRoute;
  const pageChanged = selectedLink.dataset.targetPage !== currentAppPage;
  currentAppRoute = selectedLink.dataset.pageRoute;
  currentAppPage = selectedLink.dataset.targetPage;
  if (currentAppRoute === 'register-donor') updateDonorRegistrationAccess();

  document.querySelectorAll('main [data-page-view]').forEach((view) => {
    const shouldShow = view.dataset.pageView === currentAppPage;
    if (shouldShow) {
      const wasHidden = view.hidden;
      view.hidden = false;
      if (pageChanged && wasHidden) animatePageEntry(view);
    } else {
      view.hidden = true;
      view.classList.remove('page-enter');
    }
  });

  navigationLinks.forEach((link) => {
    const isCurrentRoute = link === selectedLink;
    link.classList.toggle('active', isCurrentRoute);
    if (isCurrentRoute) {
      link.setAttribute('aria-current', 'page');
    } else {
      link.removeAttribute('aria-current');
    }
  });

  if (currentAppPage === 'account') {
    switchAuthTab(selectedLink.dataset.authTab || 'login', routeChanged && !pageChanged);
  }
  if (currentAppPage === 'find-donors') {
    window.setTimeout(() => {
      ensureMatchMap();
      if (matchMap) matchMap.invalidateSize();
    }, 60);
  }
}
function navigateToAppRoute(route) {
  const nextHash = `#${route}`;
  if (window.location.hash === nextHash) {
    updateAppPageFromHash();
    return;
  }
  window.location.hash = route;
}

function switchAuthTab(tabName, animate = false) {
  const tabs = ['login', 'register', 'profile'];
  tabs.forEach(name => {
    const pane = document.getElementById(`pane-${name}`);
    if (!pane) return;

    if (name === tabName) {
      pane.style.display = 'block';
      pane.classList.add('active');
      if (animate) animatePageEntry(pane);
    } else {
      pane.style.display = 'none';
      pane.classList.remove('active');
    }
  });

  if (tabName === 'profile') {
    const hasProfile = Boolean(currentUser);
    const profileCard = document.getElementById('profile-card');
    const loginMessage = document.getElementById('profile-login-required');
    if (profileCard) profileCard.hidden = !hasProfile;
    if (loginMessage) loginMessage.hidden = hasProfile;
  }
}

function updateAccountNavigation(isAuthenticated) {
  const signInLink = document.querySelector('#top-navigation [data-page-route="sign-in"]');
  const createAccountLink = document.querySelector('#top-navigation [data-page-route="create-account"]');
  const profileLink = document.querySelector('#top-navigation [data-page-route="my-profile"]');

  if (signInLink) {
    signInLink.hidden = isAuthenticated;
    signInLink.style.display = isAuthenticated ? 'none' : '';
  }
  if (createAccountLink) {
    createAccountLink.hidden = isAuthenticated;
    createAccountLink.style.display = isAuthenticated ? 'none' : '';
  }
  if (profileLink) {
    profileLink.hidden = !isAuthenticated;
    profileLink.style.display = isAuthenticated ? '' : 'none';
  }
}

function setProfileImagePreview(imageId, emptyId, imageData) {
  const image = document.getElementById(imageId);
  const empty = document.getElementById(emptyId);
  if (!image || !empty) return;
  if (imageData) {
    image.src = imageData;
    image.hidden = false;
    empty.hidden = true;
  } else {
    image.removeAttribute('src');
    image.hidden = true;
    empty.hidden = false;
  }
}

function renderAccountAvatar(container, imageData, fallback) {
  if (!container) return;
  container.replaceChildren();
  if (imageData) {
    const image = document.createElement('img');
    image.src = imageData;
    image.alt = 'Profile picture';
    container.appendChild(image);
    return;
  }
  container.textContent = fallback;
}

function readProfileImage(file) {
  if (!file) return Promise.resolve('');
  if (!['image/jpeg', 'image/png'].includes(file.type)) {
    return Promise.reject(new Error('Choose a JPEG or PNG picture.'));
  }
  if (file.size > 10 * 1024 * 1024) {
    return Promise.reject(new Error('Choose a picture smaller than 10 MB.'));
  }

  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onerror = () => reject(new Error('Could not read that picture.'));
    reader.onload = () => {
      const image = new Image();
      image.onerror = () => reject(new Error('That picture could not be opened.'));
      image.onload = () => {
        const maxDimension = 384;
        const scale = Math.min(1, maxDimension / Math.max(image.naturalWidth, image.naturalHeight));
        const canvas = document.createElement('canvas');
        canvas.width = Math.max(1, Math.round(image.naturalWidth * scale));
        canvas.height = Math.max(1, Math.round(image.naturalHeight * scale));
        const context = canvas.getContext('2d');
        if (!context) {
          reject(new Error('Could not prepare that picture.'));
          return;
        }
        context.drawImage(image, 0, 0, canvas.width, canvas.height);
        let quality = 0.82;
        let result = canvas.toDataURL('image/jpeg', quality);
        while (result.length > 700000 && quality > 0.5) {
          quality -= 0.1;
          result = canvas.toDataURL('image/jpeg', quality);
        }
        if (result.length > 700000) {
          reject(new Error('That picture is too detailed. Choose a smaller image.'));
          return;
        }
        resolve(result);
      };
      image.src = reader.result;
    };
    reader.readAsDataURL(file);
  });
}

async function handleProfileImageSelection(inputId, previewId, emptyId, feedbackId) {
  const input = document.getElementById(inputId);
  const file = input && input.files && input.files[0];
  if (!input || !file) return;
  input.dataset.imageData = '';
  if (inputId === 'account-profile-image') {
    document.getElementById('save-profile-picture-btn').disabled = true;
  }
  try {
    const imageData = await readProfileImage(file);
    input.dataset.imageData = imageData;
    setProfileImagePreview(previewId, emptyId, imageData);
    if (inputId === 'account-profile-image') {
      document.getElementById('save-profile-picture-btn').disabled = false;
    }
  } catch (error) {
    input.value = '';
    input.dataset.imageData = '';
    setProfileImagePreview(
      previewId,
      emptyId,
      inputId === 'account-profile-image' && currentUser ? (currentUser.profile_image || '') : ''
    );
    showFeedback(feedbackId, error.message, true);
  }
}

function renderProfile(user) {
  if (!currentUser || currentUser.id !== user.id) donorRecords = [];
  currentUser = user;
  updateAccountNavigation(true);
  updateDonorRegistrationAccess();
  loadDonors();
  loadBloodRequests();

  document.getElementById('profile-name').textContent = user.name || 'User';
  renderAccountAvatar(document.getElementById('profile-avatar'), user.profile_image, '👤');
  setProfileImagePreview('account-profile-image-preview', 'account-profile-image-empty', user.profile_image || '');
  const accountImageInput = document.getElementById('account-profile-image');
  if (accountImageInput) {
    accountImageInput.value = '';
    accountImageInput.dataset.imageData = '';
    document.getElementById('save-profile-picture-btn').disabled = true;
  }
  document.getElementById('profile-email').textContent = user.email || '—';
  document.getElementById('profile-id').textContent = user.id || '—';
  const accountNameInput = document.getElementById('account-name');
  if (accountNameInput) accountNameInput.value = user.name || '';
  document.getElementById('account-blood-group').value = user.blood_group || '';
  document.getElementById('account-phone').value = user.phone || '';
  document.getElementById('account-city').value = user.city || '';
  updateDonorRegistrationAccess();

  if (user.created_at) {
    const createdDate = new Date(user.created_at);
    document.getElementById('profile-created').textContent = createdDate.toLocaleDateString(undefined, {
      year: 'numeric',
      month: 'short',
      day: 'numeric',
      hour: '2-digit',
      minute: '2-digit',
    });
  } else {
    document.getElementById('profile-created').textContent = 'Just now';
  }

  const statusEl = document.getElementById('header-user-status');
  if (statusEl) {
    statusEl.replaceChildren();
    if (user.profile_image) {
      const avatar = document.createElement('img');
      avatar.className = 'auth-avatar';
      avatar.src = user.profile_image;
      avatar.alt = '';
      statusEl.appendChild(avatar);
    }
    statusEl.appendChild(document.createTextNode('Signed in as\u00A0\u00A0'));
    const name = document.createElement('strong');
    name.textContent = user.name || 'User';
    statusEl.appendChild(name);
    statusEl.hidden = false;
  }

  const authBtn = document.getElementById('header-auth-btn');
  if (authBtn) {
    authBtn.textContent = 'View Profile';
  }

  const badgeEl = document.getElementById('auth-badge');
  if (badgeEl) {
    badgeEl.textContent = 'Signed In';
    badgeEl.className = 'badge badge-available';
  }

  if (currentAppRoute === 'sign-in' || currentAppRoute === 'create-account') {
    navigateToAppRoute('my-profile');
  } else if (currentAppRoute === 'my-profile') {
    switchAuthTab('profile');
  }
}

function setLoggedOutState() {
  updateAccountNavigation(false);
  currentUser = null;
  donorRecords = [];
  clearToken();
  updateDonorRegistrationAccess();
  loadDonors();
  loadBloodRequests();

  const statusEl = document.getElementById('header-user-status');
  if (statusEl) {
    statusEl.textContent = '';
    statusEl.hidden = true;
  }

  const authBtn = document.getElementById('header-auth-btn');
  if (authBtn) {
    authBtn.textContent = 'Sign In';
  }

  const badgeEl = document.getElementById('auth-badge');
  if (badgeEl) {
    badgeEl.textContent = 'Guest';
    badgeEl.className = 'badge badge-guest';
  }

  if (currentAppRoute === 'my-profile') {
    switchAuthTab('profile');
  } else if (currentAppRoute === 'sign-in') {
    switchAuthTab('login');
  }
}

async function checkAuthAndLoadProfile() {
  const token = getToken();
  updateAccountNavigation(Boolean(token));
  if (!token) {
    setLoggedOutState();
    return;
  }

  try {
    const res = await fetch('/api/auth/me', {
      method: 'GET',
      headers: {
        'Authorization': `Bearer ${token}`,
      },
    });

    if (!res.ok) {
      setLoggedOutState();
      return;
    }

    const user = await res.json();
    renderProfile(user);
  } catch (err) {
    console.warn('Could not verify authentication session:', err);
    setLoggedOutState();
  }
}

async function handleRegisterSubmit(e) {
  e.preventDefault();

  const name = document.getElementById('reg-name').value.trim();
  const email = document.getElementById('reg-email').value.trim();
  const phone = document.getElementById('reg-phone').value.trim();
  const blood_group = document.getElementById('reg-blood-group').value;
  const city = document.getElementById('reg-city').value.trim();
  const password = document.getElementById('reg-password').value;

  if (password.length < 6) {
    showFeedback('register-feedback', 'Password must be at least 6 characters long.', true);
    return;
  }

  const imageInput = document.getElementById('reg-profile-image');
  if (imageInput.files && imageInput.files[0] && !imageInput.dataset.imageData) {
    try {
      imageInput.dataset.imageData = await readProfileImage(imageInput.files[0]);
      setProfileImagePreview('reg-profile-image-preview', 'reg-profile-image-empty', imageInput.dataset.imageData);
    } catch (error) {
      showFeedback('register-feedback', error.message, true);
      return;
    }
  }
  const payload = {
    name, email, phone, blood_group, city, password,
    profile_image: imageInput.dataset.imageData || '',
  };

  try {
    const res = await fetch('/api/auth/register', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload),
    });

    const data = await res.json();

    if (!res.ok) {
      showFeedback('register-feedback', data.error || 'Registration failed.', true);
      return;
    }

    setToken(data.token);
    document.getElementById('register-form').reset();
    imageInput.dataset.imageData = '';
    setProfileImagePreview('reg-profile-image-preview', 'reg-profile-image-empty', '');
    renderProfile(data.user);
    navigateToAppRoute('my-profile');
    showFeedback('profile-feedback', `Account created successfully! Welcome to LifeLink, ${data.user.name}.`, false);
  } catch (err) {
    showFeedback('register-feedback', `Network error: ${err.message}`, true);
  }
}

async function saveAccountProfile(payload, feedbackId, successMessage) {
  let donorWasAvailable = donorRecords.some((donor) =>
    donor.owner_user_id === currentUser.id && Boolean(donor.availability));
  try {
    const myDonorResponse = await fetch('/api/donors/mine', {
      headers: { 'Authorization': 'Bearer ' + getToken() },
    });
    if (myDonorResponse.ok) {
      const myDonors = await myDonorResponse.json();
      donorWasAvailable = Array.isArray(myDonors) && myDonors.some((donor) => Boolean(donor.availability));
    }
  } catch {
    // Keep the already-loaded donor status if the ownership lookup is temporarily unavailable.
  }
  try {
    const res = await fetch('/api/auth/me', {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json', 'Authorization': 'Bearer ' + getToken() },
      body: JSON.stringify(payload),
    });
    const data = await readAPIResponse(res, 'Could not save your account.');
    if (!res.ok) throw new Error(data.error || 'Could not save your account.');

    renderProfile(data);
    if (donorWasAvailable) {
      const syncResponse = await fetch('/api/donors/mine', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json', 'Authorization': 'Bearer ' + getToken() },
        body: JSON.stringify({ availability: true }),
      });
      const syncData = await readAPIResponse(syncResponse, 'Could not refresh your donor listing.');
      if (!syncResponse.ok) throw new Error(syncData.error || 'Your account was saved, but the donor listing could not be refreshed.');
    }
    await loadDonors();
    showFeedback(feedbackId, successMessage, false);
    return true;
  } catch (err) {
    showFeedback(feedbackId, err.message || 'Could not save your account.', true);
    return false;
  }
}

async function handleAccountDetailsSubmit(e) {
  e.preventDefault();
  if (!currentUser || !getToken()) {
    showFeedback('account-details-feedback', 'Sign in to update your account details.', true);
    return;
  }

  const editedName = document.getElementById('account-name') ? document.getElementById('account-name').value.trim() : '';
  if (!editedName) {
    showFeedback('account-details-feedback', 'Full name cannot be empty.', true);
    return;
  }
  await saveAccountProfile({
    name: editedName,
    phone: document.getElementById('account-phone').value.trim(),
    blood_group: document.getElementById('account-blood-group').value,
    city: document.getElementById('account-city').value.trim(),
    profile_image: currentUser.profile_image || '',
  }, 'account-details-feedback', 'Account details saved.');
}

async function handleProfilePictureSave() {
  if (!currentUser || !getToken()) {
    showFeedback('profile-picture-feedback', 'Sign in to update your profile picture.', true);
    return;
  }

  const input = document.getElementById('account-profile-image');
  const saveButton = document.getElementById('save-profile-picture-btn');
  let imageData = input.dataset.imageData || '';
  if (!imageData && input.files && input.files[0]) {
    try {
      imageData = await readProfileImage(input.files[0]);
      input.dataset.imageData = imageData;
      setProfileImagePreview('account-profile-image-preview', 'account-profile-image-empty', imageData);
    } catch (error) {
      showFeedback('profile-picture-feedback', error.message, true);
      return;
    }
  }
  if (!imageData) {
    showFeedback('profile-picture-feedback', 'Choose a picture first.', true);
    return;
  }

  saveButton.disabled = true;
  const saved = await saveAccountProfile({
    profile_image: imageData,
  }, 'profile-picture-feedback', 'Profile picture saved.');
  if (!saved && input.dataset.imageData) saveButton.disabled = false;
}

async function handleLoginSubmit(e) {
  e.preventDefault();

  const email = document.getElementById('login-email').value.trim();
  const password = document.getElementById('login-password').value;

  const payload = { email, password };

  try {
    const res = await fetch('/api/auth/login', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload),
    });

    const data = await res.json();

    if (!res.ok) {
      showFeedback('login-feedback', data.error || 'Login failed.', true);
      return;
    }

    setToken(data.token);
    document.getElementById('login-form').reset();
    renderProfile(data.user);
    navigateToAppRoute('my-profile');
    showFeedback('profile-feedback', `Signed in successfully. Welcome back, ${data.user.name}!`, false);
  } catch (err) {
    showFeedback('login-feedback', `Network error: ${err.message}`, true);
  }
}

function handleLogout() {
  setLoggedOutState();
  navigateToAppRoute('sign-in');
  showFeedback('login-feedback', 'You have been logged out cleanly.', false);
}

function toggleDeleteAccountPanel(show) {
  const panel = document.getElementById('delete-account-panel');
  const pwdInput = document.getElementById('delete-account-password');
  if (!panel) return;
  panel.hidden = !show;
  if (!show && pwdInput) {
    pwdInput.value = '';
  } else if (show && pwdInput) {
    pwdInput.focus();
  }
}

async function handleDeleteAccountSubmit(e) {
  e.preventDefault();
  if (!currentUser || !getToken()) {
    showFeedback('delete-account-feedback', 'Please sign in first.', true);
    return;
  }
  const pwdInput = document.getElementById('delete-account-password');
  const password = pwdInput ? pwdInput.value : '';
  if (!password) {
    showFeedback('delete-account-feedback', 'Please enter your password first.', true);
    return;
  }
  const confirmed = window.confirm(
    'Are you sure you want to delete your account permanently? All donor profiles, blood requests, and offers created by this account will be permanently removed.'
  );
  if (!confirmed) return;

  const confirmBtn = document.getElementById('confirm-delete-account-btn');
  if (confirmBtn) confirmBtn.disabled = true;
  try {
    const res = await fetch('/api/auth/me', {
      method: 'DELETE',
      headers: {
        'Content-Type': 'application/json',
        'Authorization': 'Bearer ' + getToken(),
      },
      body: JSON.stringify({ password }),
    });
    const data = await readAPIResponse(res, 'Could not delete your account.');
    if (!res.ok) {
      showFeedback('delete-account-feedback', data.error || 'Could not delete your account.', true);
      return;
    }
    toggleDeleteAccountPanel(false);
    setLoggedOutState();
    loadStats();
    navigateToAppRoute('sign-in');
    showFeedback('login-feedback', data.message || 'Your account and all associated data have been permanently deleted.', false);
  } catch (err) {
    showFeedback('delete-account-feedback', err.message || 'Could not delete your account.', true);
  } finally {
    if (confirmBtn) confirmBtn.disabled = false;
  }
}

function handleHeaderAuthClick() {
  navigateToAppRoute(currentUser ? 'my-profile' : 'sign-in');
}

// -------------------------------------------------------------
// 3. VOLUNTEER DONOR LISTING & REGISTRATION
// -------------------------------------------------------------

function donorDirectoryIdentityMarkup(donor) {
  const imageData = typeof donor.profile_image === 'string' &&
    /^data:image\/(jpeg|png);base64,/.test(donor.profile_image)
    ? donor.profile_image
    : '';
  const avatar = imageData
    ? '<img class="donor-avatar" src="' + escapeHTML(imageData) + '" alt="">'
    : '';
  return '<span class="donor-directory-person">' + avatar +
    '<strong>' + escapeHTML(donor.name) + '</strong></span>';
}

async function loadDonors() {
  updateDonorRegistrationAccess();
  const tbody = document.getElementById('donors-tbody');
  tbody.innerHTML = '<tr><td colspan="5" class="text-center text-muted">Loading donors...</td></tr>';

  try {
    const res = await fetch('/api/donors');
    if (!res.ok) {
      throw new Error(`Server returned HTTP ${res.status}`);
    }
    const responseDonors = await res.json();
    const allDonors = Array.isArray(responseDonors) ? responseDonors : [];
    const publicDonors = allDonors.filter((donor) => Boolean(donor.availability));
    let myDonors = [];
    if (currentUser && getToken()) {
      const myResponse = await fetch('/api/donors/mine', {
        headers: { 'Authorization': 'Bearer ' + getToken() },
      });
      if (myResponse.ok) {
        const ownRecords = await myResponse.json();
        myDonors = Array.isArray(ownRecords) ? ownRecords : [];
      } else if (myResponse.status === 400 || myResponse.status === 404 || myResponse.status === 405) {
        // Older server processes may not have the owner-list route yet.
        myDonors = allDonors.filter((donor) => donor.owner_user_id === currentUser.id);
      } else {
        throw new Error('Could not load your donor profile. Please sign in again and refresh the page.');
      }
    }

    const donorMap = new Map(publicDonors.map((donor) => [donor.id, donor]));
    myDonors.forEach((donor) => donorMap.set(donor.id, donor));
    donorRecords = Array.from(donorMap.values());
    renderMyDonorProfiles();
    updateDonorRegistrationAccess();

    if (publicDonors.length === 0) {
      tbody.innerHTML = '<tr><td colspan="5" class="text-center text-muted">No donors are currently available. Manage your donor profile from My account or register as a donor.</td></tr>';
      return;
    }

    tbody.innerHTML = publicDonors.map(d => {
      return `
        <tr>
          <td>${donorDirectoryIdentityMarkup(d)}</td>
          <td><span class="badge badge-blood">${escapeHTML(d.blood_group)}</span></td>
          <td>
            ${escapeHTML(d.city)}

          </td>
          <td>
            <div>${escapeHTML(d.phone)}</div>
            <small class="text-muted">${escapeHTML(d.email)}</small>
          </td>
          <td>
            <span class="badge ${d.availability ? 'badge-available' : 'badge-unavailable'}">
              ${d.availability ? 'Available' : 'Unavailable'}
            </span>
          </td>
        </tr>
      `;
    }).join('');
    tbody.querySelectorAll('tr').forEach((row, index) => {
      const donor = publicDonors[index];
      row.dataset.donorGroup = donor.blood_group;
      row.dataset.donorSearch = [donor.name, donor.blood_group, donor.city].join(' ').toLowerCase();
    });
    applyDonorDirectoryFilters();
  } catch (err) {
    tbody.innerHTML = `<tr><td colspan="5" class="text-center text-muted">Failed to load donors: ${escapeHTML(err.message)}</td></tr>`;
  }
}

function renderMyDonorProfiles() {
  const section = document.getElementById('my-donor-section');
  const content = document.getElementById('my-donor-profile-content');
  if (!section || !content) return;

  const signedIn = Boolean(currentUser && getToken());
  section.hidden = !signedIn;
  if (!signedIn) {
    content.innerHTML = '';
    return;
  }

  const mine = donorRecords.filter((donor) => donor.owner_user_id === currentUser.id);
  const submitted = mine.some((donor) => Boolean(donor.availability));
  const imageData = currentUser.profile_image &&
    /^data:image\/(jpeg|png);base64,/.test(currentUser.profile_image)
    ? currentUser.profile_image
    : '';
  const identity = imageData
    ? '<div class="my-donor-identity"><img class="donor-avatar" src="' + escapeHTML(imageData) + '" alt=""><strong>' + escapeHTML(currentUser.name) + '</strong></div>'
    : '';
  content.innerHTML = identity + (submitted
    ? '<p>Your donor information is submitted and visible in the Donor Directory.</p>'
    : '<p>Your donor information is not submitted to the Donor Directory.</p><a class="btn btn-secondary btn-sm" href="#register-donor">Go to Become a Donor</a>');
}

function applyDonorDirectoryFilters() {
  const tbody = document.getElementById('donors-tbody');
  const search = document.getElementById('donor-directory-search');
  const bloodGroup = document.getElementById('donor-directory-blood-group');
  if (!tbody || !search || !bloodGroup) return;

  const query = search.value.trim().toLowerCase();
  const selectedGroup = bloodGroup.value;
  const rows = Array.from(tbody.querySelectorAll('tr[data-donor-group]'));
  if (rows.length === 0) return;

  let visibleCount = 0;
  rows.forEach((row) => {
    const matches = (!selectedGroup || row.dataset.donorGroup === selectedGroup) &&
      (!query || row.dataset.donorSearch.includes(query));
    row.hidden = !matches;
    if (matches) visibleCount += 1;
  });

  let emptyRow = document.getElementById('donor-directory-filter-empty');
  if (visibleCount === 0) {
    if (!emptyRow) {
      emptyRow = document.createElement('tr');
      emptyRow.id = 'donor-directory-filter-empty';
      emptyRow.innerHTML = '<td colspan="5" class="text-center text-muted">No available donors match these filters.</td>';
      tbody.appendChild(emptyRow);
    }
  } else if (emptyRow) {
    emptyRow.remove();
  }
}

function renderMyBloodRequests(requests) {
  const section = document.getElementById('my-request-section');
  const list = document.getElementById('my-request-list');
  if (!section || !list) return;

  const signedIn = Boolean(currentUser && getToken());
  section.hidden = !signedIn;
  requestRecords = signedIn && Array.isArray(requests) ? requests.filter((request) => request.owner_user_id === currentUser.id) : [];
  if (!signedIn) {
    list.innerHTML = '';
    return;
  }
  if (requestRecords.length === 0) {
    list.innerHTML = '<div class="my-donor-empty"><p>You have not submitted a blood request from this account.</p><a class="btn btn-primary" href="#submit-request">Submit a blood request</a></div>';
    return;
  }

  list.innerHTML = requestRecords.map((request) => {
    const status = String(request.status || 'open').toLowerCase();
    const urgency = String(request.urgency || 'normal').toLowerCase();
    const actions = status === 'open'
      ? '<button type="button" class="btn btn-secondary btn-sm" data-request-action="edit" data-request-id="' + escapeHTML(request.id) + '">Edit request</button>' +
        '<button type="button" class="btn btn-success btn-sm" data-request-action="fulfill" data-request-id="' + escapeHTML(request.id) + '">Mark fulfilled</button>' +
        '<button type="button" class="btn btn-danger btn-sm" data-request-action="delete" data-request-id="' + escapeHTML(request.id) + '">Delete request</button>'
      : '<button type="button" class="btn btn-danger btn-sm" data-request-action="delete" data-request-id="' + escapeHTML(request.id) + '">Delete request</button>';
    return '<article class="my-request-card">' +
      '<div class="my-donor-card-header"><div><h4>' + escapeHTML(request.patient_name) + '</h4>' +
      '<p><span class="badge badge-blood">' + escapeHTML(request.blood_group) + '</span> <span class="badge badge-bags">' + escapeHTML(Number(request.bags_needed || 1)) + ' bag' + (Number(request.bags_needed || 1) === 1 ? '' : 's') + '</span> · ' + escapeHTML(request.hospital) + ' · ' + escapeHTML(request.city) + '</p></div>' +
      '<div class="my-request-badges"><span class="badge badge-' + escapeHTML(urgency) + '">' + escapeHTML(urgency.toUpperCase()) + '</span> ' +
      '<span class="badge ' + (status === 'fulfilled' ? 'badge-fulfilled' : 'badge-open') + '">' + escapeHTML(status) + '</span></div></div>' +
      '<div class="my-donor-contact"><span>Contact: ' + escapeHTML(request.contact_phone) + '</span></div>' +
      renderOffersMarkup(request.offers) +
      '<div class="donor-actions">' + actions + '</div></article>';
  }).join('');
}

async function loadMyBloodRequests() {
  if (!currentUser || !getToken()) {
    renderMyBloodRequests([]);
    return;
  }
  try {
    const res = await fetch('/api/requests/mine', {
      headers: { 'Authorization': 'Bearer ' + getToken() },
    });
    if (res.status === 400 || res.status === 404 || res.status === 405) {
      // Older server processes may not have the owner-list route yet.
      const allRes = await fetch('/api/requests');
      const allRequests = await allRes.json();
      if (!allRes.ok) throw new Error('Could not load your blood requests.');
      const ownRequests = Array.isArray(allRequests)
        ? allRequests.filter((request) => request.owner_user_id === currentUser.id)
        : [];
      renderMyBloodRequests(ownRequests);
      return;
    }
    const data = await res.json();
    if (!res.ok) throw new Error(data.error || 'Could not load your blood requests.');
    renderMyBloodRequests(Array.isArray(data) ? data : []);
  } catch (err) {
    renderMyBloodRequests([]);
    const list = document.getElementById('my-request-list');
    if (list) list.innerHTML = '<p class="feedback-msg error">' + escapeHTML(err.message) + '</p>';
  }
}

function getLocalDateOnly(date) {
  const year = date.getFullYear();
  const month = String(date.getMonth() + 1).padStart(2, '0');
  const day = String(date.getDate()).padStart(2, '0');
  return `${year}-${month}-${day}`;
}

function addDaysToDateOnly(dateText, days) {
  const [year, month, day] = dateText.split('-').map(Number);
  const date = new Date(year, month - 1, day);
  date.setDate(date.getDate() + days);
  return getLocalDateOnly(date);
}

function formatDateOnly(dateText) {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(dateText)) return 'Unknown date';
  const [year, month, day] = dateText.split('-').map(Number);
  return new Date(year, month - 1, day).toLocaleDateString(undefined, {
    year: 'numeric', month: 'short', day: 'numeric',
  });
}

function updateDonorRegistrationAccess() {
  const form = document.getElementById('donor-form');
  const loginPrompt = document.getElementById('donor-login-required');
  const description = document.getElementById('donor-section-desc');
  const signedIn = Boolean(currentUser && getToken());
  if (form) form.hidden = !signedIn;
  if (loginPrompt) loginPrompt.hidden = signedIn;

  const summary = {
    name: document.getElementById('donor-summary-name'),
    bloodGroup: document.getElementById('donor-summary-blood-group'),
    email: document.getElementById('donor-summary-email'),
    phone: document.getElementById('donor-summary-phone'),
    city: document.getElementById('donor-summary-city'),
  };
  const readiness = document.getElementById('donor-availability');
  const submitButton = document.getElementById('donor-submit-btn');
  const unsubmitButton = document.getElementById('donor-unsubmit-btn');
  const incomplete = document.getElementById('donor-profile-incomplete');
  if (!signedIn) {
    Object.values(summary).forEach((element) => { if (element) element.textContent = '—'; });
    if (readiness) readiness.checked = false;
    if (submitButton) submitButton.disabled = true;
    if (unsubmitButton) unsubmitButton.disabled = true;
    if (incomplete) incomplete.hidden = true;
    if (description) description.textContent = 'Sign in to become a donor.';
    return;
  }

  summary.name.textContent = currentUser.name || '—';
  summary.bloodGroup.textContent = currentUser.blood_group || '—';
  summary.email.textContent = currentUser.email || '—';
  summary.phone.textContent = currentUser.phone || '—';
  summary.city.textContent = currentUser.city || '—';

  const ownProfile = donorRecords.find((donor) => donor.owner_user_id === currentUser.id);
  const submitted = Boolean(ownProfile && ownProfile.availability);
  const detailsComplete = Boolean(
    currentUser.name && currentUser.email && currentUser.phone &&
    currentUser.blood_group && currentUser.city
  );
  readiness.checked = submitted;
  submitButton.disabled = !detailsComplete;
  unsubmitButton.disabled = !submitted;
  incomplete.hidden = detailsComplete;
  if (description) {
    description.textContent = detailsComplete
      ? 'Your donor information is copied from your account.'
      : 'Complete your blood group, phone, and location in My Account first.';
  }
}

function renderDonorActions(donor) {
  if (!currentUser || donor.owner_user_id !== currentUser.id) {
    return '<span class="text-muted">Owner managed</span>';
  }
  const donorID = escapeHTML(donor.id);
  const donorName = escapeHTML(donor.name);
  return '<div class="donor-actions">' +
    '<button type="button" class="btn btn-secondary btn-sm" data-donor-action="edit" data-donor-id="' + donorID + '">Edit Profile</button>' +
    '<button type="button" class="btn btn-secondary btn-sm" data-donor-action="record" data-donation-action="record" data-donor-id="' + donorID + '" data-donor-name="' + donorName + '">Record Donation</button>' +
    '<button type="button" class="btn btn-secondary btn-sm" data-donor-action="availability" data-donor-id="' + donorID + '">Hide from directory</button>' +
    '<button type="button" class="btn btn-danger btn-sm" data-donor-action="delete" data-donor-id="' + donorID + '">Delete Profile</button>' +
    '</div>';
}

function openDonorEditor(donor) {
  if (!currentUser || !getToken() || donor.owner_user_id !== currentUser.id) {
    showFeedback('donor-list-feedback', 'Only the signed-in account that registered this profile can edit it.', true);
    return;
  }
  document.getElementById('donor-id').value = donor.id;
  document.getElementById('donor-name').value = donor.name || '';
  document.getElementById('donor-email').value = donor.email || '';
  document.getElementById('donor-phone').value = donor.phone || '';
  document.getElementById('donor-blood-group').value = donor.blood_group || '';
  document.getElementById('donor-city').value = donor.city || '';
  document.getElementById('donor-availability').checked = Boolean(donor.availability);
  document.getElementById('donor-section-title').textContent = 'Edit My Volunteer Donor Profile';
  document.getElementById('donor-section-desc').textContent = 'Only your signed-in account can update or delete this profile.';
  document.getElementById('donor-submit-btn').textContent = 'Save Profile Changes';
  document.getElementById('cancel-donor-edit-btn').hidden = false;
  navigateToAppRoute('register-donor');
  window.setTimeout(() => document.getElementById('donor-form').scrollIntoView({ behavior: 'smooth', block: 'nearest' }), 0);
}

async function handleDonorTableAction(event) {
  const button = event.target.closest('[data-donor-action]');
  if (!button) return;
  const donor = donorRecords.find((item) => item.id === button.dataset.donorId);
  if (!currentUser || !getToken() || !donor || donor.owner_user_id !== currentUser.id) {
    showFeedback('donor-list-feedback', 'Only the signed-in account that registered this profile can manage it.', true);
    return;
  }
  if (button.dataset.donorAction === 'edit') {
    openDonorEditor(donor);
    return;
  }
  const feedbackId = button.closest('#my-donor-profile-content') ? 'my-donor-feedback' : 'donor-list-feedback';
  if (button.dataset.donorAction === 'record') {
    navigateToAppRoute('registered-donors');
    openDonationFormForDonor(donor);
    return;
  }
  if (button.dataset.donorAction === 'availability') {
    const available = !donor.availability;
    try {
      const res = await fetch('/api/donors/' + encodeURIComponent(donor.id), {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json', 'Authorization': 'Bearer ' + getToken() },
        body: JSON.stringify({
          name: donor.name,
          email: donor.email,
          phone: donor.phone,
          blood_group: donor.blood_group,
          city: donor.city,
          availability: available,
        }),
      });
      const data = await res.json();
      if (!res.ok) throw new Error(data.error || 'Could not update donor availability.');
      await loadDonors();
      showFeedback(feedbackId, available ? 'Your donor profile is visible in the directory again.' : 'Your donor profile is hidden from the public directory.', false);
    } catch (err) {
      showFeedback(feedbackId, err.message || 'Could not update donor availability.', true);
    }
    return;
  }
  if (button.dataset.donorAction !== 'delete') return;
  if (!window.confirm('Delete your donor profile and its donation history? This cannot be undone.')) return;

  try {
    const res = await fetch('/api/donors/' + encodeURIComponent(donor.id), {
      method: 'DELETE',
      headers: { 'Authorization': 'Bearer ' + getToken() },
    });
    const data = await res.json();
    if (!res.ok) throw new Error(data.error || 'Could not delete this donor profile.');
    if (document.getElementById('donor-id').value === donor.id) resetDonorForm();
    await loadDonors();
    showFeedback(feedbackId, 'Your donor profile and its donation history were deleted.', false);
  } catch (err) {
    showFeedback(feedbackId, err.message || 'Could not delete this donor profile.', true);
  }
}

function openDonationForm(event) {
  const button = event.target.closest('[data-donation-action="record"]');
  if (!button) return;
  openDonationFormForDonor({ id: button.dataset.donorId, name: button.dataset.donorName });
}

function openDonationFormForDonor(donor) {
  const form = document.getElementById('donation-record-form');
  const dateInput = document.getElementById('donation-date');
  const today = getLocalDateOnly(new Date());
  document.getElementById('donation-donor-id').value = donor.id;
  document.getElementById('donation-donor-name').textContent = 'Donor: ' + donor.name;
  dateInput.max = today;
  dateInput.value = today;
  form.hidden = false;
  form.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
}

async function handleDonationRecordSubmit(event) {
  event.preventDefault();
  const donorId = document.getElementById('donation-donor-id').value;
  const donationDate = document.getElementById('donation-date').value;
  const location = document.getElementById('donation-location').value.trim();

  try {
    const res = await fetch(`/api/donors/${encodeURIComponent(donorId)}/donations`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'Authorization': `Bearer ${getToken() || ''}` },
      body: JSON.stringify({ donation_date: donationDate, location }),
    });
    const data = await res.json();
    if (!res.ok) {
      showFeedback('donation-record-feedback', data.error || 'Could not record donation.', true);
      return;
    }

    showFeedback('donation-record-feedback', `Donation saved. App reminder date: ${formatDateOnly(data.next_reminder_date)} (120-day reminder only).`, false);
    document.getElementById('donation-location').value = '';
    document.getElementById('donation-date').value = getLocalDateOnly(new Date());
    await loadDonors();
  } catch (err) {
    showFeedback('donation-record-feedback', `Network error: ${err.message}`, true);
  }
}

function closeDonationForm() {
  const form = document.getElementById('donation-record-form');
  form.reset();
  form.hidden = true;
}

async function submitDonorAvailability(availability) {
  if (!currentUser || !getToken()) {
    updateDonorRegistrationAccess();
    showFeedback('donor-form-feedback', 'Sign in before submitting your donor information.', true);
    return;
  }
  if (availability && !document.getElementById('donor-availability').checked) {
    showFeedback('donor-form-feedback', 'Tick “Are you ready for blood donation?” before submitting.', true);
    return;
  }

  const submitButton = document.getElementById('donor-submit-btn');
  const unsubmitButton = document.getElementById('donor-unsubmit-btn');
  submitButton.disabled = true;
  unsubmitButton.disabled = true;
  try {
    const res = await fetch('/api/donors/mine', {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json', 'Authorization': 'Bearer ' + getToken() },
      body: JSON.stringify(Object.assign({ availability }, donorPinCoords ? { latitude: donorPinCoords.lat, longitude: donorPinCoords.lng } : {})),
    });
    const data = await readAPIResponse(res, "Could not update donor submission.");
    if (!res.ok) throw new Error(data.error || 'Could not update donor submission.');

    await loadDonors();
    loadStats();
    showFeedback(
      'donor-form-feedback',
      availability
        ? 'Submitted. Your account information now appears in the Donor Directory.'
        : 'Unsubmitted. Your information has been removed from the Donor Directory.',
      false
    );
  } catch (err) {
    showFeedback('donor-form-feedback', err.message || 'Could not update donor submission.', true);
  } finally {
    updateDonorRegistrationAccess();
  }
}

async function handleDonorSubmit(e) {
  e.preventDefault();
  await submitDonorAvailability(true);
}

async function handleDonorUnsubmit() {
  await submitDonorAvailability(false);
}

// -------------------------------------------------------------
// 4. BLOOD REQUEST LISTING & CREATION (WITH URGENCY)
// -------------------------------------------------------------

async function loadBloodRequests() {
  await loadMyBloodRequests();
  const tbody = document.getElementById('requests-tbody');
  tbody.innerHTML = '<tr><td colspan="7" class="text-center text-muted">Loading requests...</td></tr>';

  const urgencyFilter = document.getElementById('filter-urgency').value;
  const sortBy = document.getElementById('sort-requests').value;
  const statusFilter = document.getElementById('filter-request-status').value;

  let url = '/api/requests?';
  const params = [];
  if (urgencyFilter) {
    params.push(`urgency=${encodeURIComponent(urgencyFilter)}`);
  }
  if (sortBy) {
    params.push(`sort=${encodeURIComponent(sortBy)}`);
  }
  if (statusFilter) {
    params.push(`status=${encodeURIComponent(statusFilter)}`);
  }
  url += params.join('&');

  try {
    const res = await fetch(url);
    if (!res.ok) {
      throw new Error(`Server returned HTTP ${res.status}`);
    }
    const requests = await res.json();

    if (!Array.isArray(requests) || requests.length === 0) {
      tbody.innerHTML = '<tr><td colspan="7" class="text-center text-muted">No blood requests found.</td></tr>';
      return;
    }

    tbody.innerHTML = requests.map(r => {
      let statusBadge = 'badge-open';
      if (r.status === 'fulfilled') statusBadge = 'badge-fulfilled';

      const urgency = (r.urgency || 'normal').toLowerCase();
      const status = (r.status || 'open').toLowerCase();
      let urgencyBadge = 'badge-normal';
      if (urgency === 'critical') urgencyBadge = 'badge-critical';
      else if (urgency === 'urgent') urgencyBadge = 'badge-urgent';

      const isOwner = currentUser && requestRecords.some((request) => request.id === r.id && request.owner_user_id === currentUser.id);
      const offers = Array.isArray(r.offers) ? r.offers : [];
      const alreadyOffered = Boolean(currentUser && offers.some((o) => o.user_id === currentUser.id));
      const offerBtn = status === 'open'
        ? (alreadyOffered
          ? '<span class="badge badge-offer-count">Offered ✓</span>'
          : `<button type="button" class="btn btn-primary btn-sm" data-request-action="offer" data-request-id="${escapeHTML(r.id)}">Offer to Donate</button>`)
        : '';
      const ownerBtns = status === 'open' && isOwner ? `
          <button type="button" class="btn btn-secondary" data-request-action="edit" data-request-id="${escapeHTML(r.id)}">Edit</button>
          <button type="button" class="btn btn-success" data-request-action="fulfill" data-request-id="${escapeHTML(r.id)}">Fulfilled</button>
          <button type="button" class="btn btn-danger" data-request-action="delete" data-request-id="${escapeHTML(r.id)}">Delete</button>
      ` : (status === 'fulfilled' && isOwner
        ? `<button type="button" class="btn btn-danger" data-request-action="delete" data-request-id="${escapeHTML(r.id)}">Delete</button>`
        : '');
      const actions = `<div class="request-actions">${offerBtn}${ownerBtns || (status === 'fulfilled' ? '<span class="text-muted">Closed</span>' : '')}</div>`;
      const offerBadge = offers.length > 0
        ? `<span class="badge badge-offer-count">${offers.length} offer${offers.length === 1 ? '' : 's'}</span>`
        : '';

      return `
        <tr>
          <td>
            <strong>${escapeHTML(r.patient_name)}</strong> ${offerBadge}
            ${renderOffersMarkup(offers)}
          </td>
          <td><span class="badge badge-blood">${escapeHTML(r.blood_group)}</span> <span class="badge badge-bags">${escapeHTML(Number(r.bags_needed || 1))} bag${Number(r.bags_needed || 1) === 1 ? '' : 's'}</span></td>
          <td><span class="badge ${urgencyBadge}">${escapeHTML(urgency.toUpperCase())}</span></td>
          <td>
            <div>${escapeHTML(r.hospital)}</div>
            <small class="text-muted">${escapeHTML(r.city)}</small>
          </td>
          <td>${escapeHTML(r.contact_phone)}</td>
          <td><span class="badge ${statusBadge}">${escapeHTML(status)}</span></td>
          <td>${actions}</td>
        </tr>
      `;
    }).join('');
  } catch (err) {
    tbody.innerHTML = `<tr><td colspan="7" class="text-center text-muted">Failed to load requests: ${escapeHTML(err.message)}</td></tr>`;
  }
}

async function handleRequestSubmit(e) {
  e.preventDefault();

  if (!getToken()) {
    showFeedback('request-form-feedback', 'Please sign in before submitting a blood request.', true);
    return;
  }

  const payload = {
    patient_name: document.getElementById('req-patient-name').value.trim(),
    blood_group: document.getElementById('req-blood-group').value,
    bags_needed: Number(document.getElementById('req-bags').value || 1),
    urgency: document.getElementById('req-urgency').value,
    hospital: document.getElementById('req-hospital').value.trim(),
    city: document.getElementById('req-city').value.trim(),
    contact_phone: document.getElementById('req-contact-phone').value.trim(),
  };
  if (requestPinCoords) {
    payload.latitude = requestPinCoords.lat;
    payload.longitude = requestPinCoords.lng;
  }

  try {
    const res = await fetch('/api/requests', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'Authorization': `Bearer ${getToken()}` },
      body: JSON.stringify(payload),
    });

    const data = await res.json();

    if (!res.ok) {
      showFeedback('request-form-feedback', data.error || 'Failed to submit blood request.', true);
      return;
    }

    let successMessage = `Request for ${data.patient_name} (${(data.urgency || 'normal').toUpperCase()}) submitted successfully!`;
    if (data.urgency === 'urgent' || data.urgency === 'critical') {
      const sentCount = Number(res.headers.get('X-Notifications-Sent') || 0);
      successMessage += sentCount > 0
        ? ` Email alert sent to ${sentCount} matching donor(s).`
        : ' No email alert was sent. Check SMTP settings, matching donors, and the server log.';
    }
    showFeedback('request-form-feedback', successMessage, false);
    document.getElementById('request-form').reset();
    document.getElementById('req-urgency').value = 'normal';
    if (document.getElementById('req-bags')) document.getElementById('req-bags').value = '1';
    requestPinCoords = null;
    const reqGpsEl = document.getElementById('req-gps-status');
    if (reqGpsEl) reqGpsEl.textContent = 'No GPS coordinates attached';

    await loadBloodRequests();
    loadStats();
  } catch (err) {
    showFeedback('request-form-feedback', `Network error: ${err.message}`, true);
  }
}

async function handleRequestTableAction(event) {
  const button = event.target.closest('[data-request-action]');
  if (!button) return;

  const requestId = button.dataset.requestId;
  const action = button.dataset.requestAction;
  if (action === 'offer') {
    await handleOfferToDonate(requestId);
    return;
  }
  const ownedRequest = requestRecords.find((request) => request.id === requestId && currentUser && request.owner_user_id === currentUser.id);
  if (!currentUser || !getToken() || !ownedRequest) {
    const feedbackId = event.currentTarget.id === 'my-request-list' ? 'my-requests-feedback' : 'request-list-feedback';
    showFeedback(feedbackId, 'Only the account that submitted this request can manage it.', true);
    return;
  }
  const fromAccount = event.currentTarget.id === 'my-request-list';
  if (action === 'delete') {
    if (!window.confirm('Delete this blood request permanently?')) return;
    try {
      const res = await fetch(`/api/requests/${encodeURIComponent(requestId)}`, {
        method: 'DELETE',
        headers: { 'Authorization': `Bearer ${getToken() || ''}` },
      });
      const data = await res.json();
      if (!res.ok) throw new Error(data.error || 'Could not delete this request.');
      await loadBloodRequests();
    } catch (err) {
      window.alert(err.message);
    }
    return;
  }
  if (action === 'edit') {
    try {
      const res = await fetch(`/api/requests/${encodeURIComponent(requestId)}`);
      const request = await res.json();
      if (!res.ok) throw new Error(request.error || 'Could not load this request.');
      if (request.status !== 'open') throw new Error('Only open requests can be edited.');

      document.getElementById('edit-request-id').value = request.id;
      document.getElementById('edit-patient-name').value = request.patient_name || '';
      document.getElementById('edit-blood-group').value = request.blood_group || '';
      document.getElementById('edit-bags').value = String(request.bags_needed || 1);
      document.getElementById('edit-urgency').value = request.urgency || 'normal';
      document.getElementById('edit-hospital').value = request.hospital || '';
      document.getElementById('edit-city').value = request.city || '';
      document.getElementById('edit-contact-phone').value = request.contact_phone || '';
      document.getElementById('request-edit-form').hidden = false;
      if (fromAccount) navigateToAppRoute('active-requests');
      document.getElementById('request-edit-form').scrollIntoView({ behavior: 'smooth', block: 'nearest' });
    } catch (err) {
      window.alert(err.message);
    }
    return;
  }

  if (action !== 'fulfill') return;
  const nextStatus = 'fulfilled';
  if (!window.confirm('Mark this blood request as fulfilled?')) return;

  try {
    const res = await fetch(`/api/requests/${encodeURIComponent(requestId)}/status`, {
      method: 'PATCH',
      headers: { 'Content-Type': 'application/json', 'Authorization': `Bearer ${getToken() || ''}` },
      body: JSON.stringify({ status: nextStatus }),
    });
    const data = await res.json();
    if (!res.ok) throw new Error(data.error || 'Could not update request status.');
    await loadBloodRequests();
  } catch (err) {
    window.alert(err.message);
  }
}

async function handleRequestEditSubmit(event) {
  event.preventDefault();
  const requestId = document.getElementById('edit-request-id').value;
  const payload = {
    patient_name: document.getElementById('edit-patient-name').value.trim(),
    blood_group: document.getElementById('edit-blood-group').value,
    bags_needed: Number(document.getElementById('edit-bags').value || 1),
    urgency: document.getElementById('edit-urgency').value,
    hospital: document.getElementById('edit-hospital').value.trim(),
    city: document.getElementById('edit-city').value.trim(),
    contact_phone: document.getElementById('edit-contact-phone').value.trim(),
  };

  try {
    const res = await fetch(`/api/requests/${encodeURIComponent(requestId)}`, {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json', 'Authorization': `Bearer ${getToken() || ''}` },
      body: JSON.stringify(payload),
    });
    const data = await res.json();
    if (!res.ok) throw new Error(data.error || 'Could not save request changes.');
    closeRequestEditForm();
    await loadBloodRequests();
  } catch (err) {
    showFeedback('request-edit-feedback', err.message, true);
  }
}

function closeRequestEditForm() {
  const form = document.getElementById('request-edit-form');
  form.reset();
  form.hidden = true;
}

// -------------------------------------------------------------
// 5. EMERGENCY DONOR COMPATIBILITY MATCHING SEARCH
// -------------------------------------------------------------

function renderOffersMarkup(offers) {
  if (!Array.isArray(offers) || offers.length === 0) return '';
  const items = offers.map((offer) => {
    const phone = String(offer.phone || '').trim();
    const phoneHref = phone.replace(/[^\d+]/g, '');
    const phoneLink = phoneHref
      ? `<a href="tel:${escapeHTML(phoneHref)}">${escapeHTML(phone)}</a>`
      : escapeHTML(phone);
    const noteText = offer.note ? ` — <em>${escapeHTML(offer.note)}</em>` : '';
    return `<div class="request-offer-item"><strong>${escapeHTML(offer.name)}</strong> <span class="badge badge-blood">${escapeHTML(offer.blood_group)}</span> · ${phoneLink}${noteText}</div>`;
  }).join('');
  return `<div class="request-offers-box"><strong>Volunteer offers (${offers.length}):</strong>${items}</div>`;
}

async function handleOfferToDonate(requestId) {
  if (!currentUser || !getToken()) {
    showFeedback('request-list-feedback', 'Please sign in first to offer to donate.', true);
    navigateToAppRoute('sign-in');
    return;
  }
  const note = window.prompt('Add a short optional note for the requester (e.g., "Can reach within 30 mins"):');
  if (note === null) return;

  try {
    const res = await fetch(`/api/requests/${encodeURIComponent(requestId)}/offers`, {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        'Authorization': 'Bearer ' + getToken(),
      },
      body: JSON.stringify({ note: note.trim() }),
    });
    const data = await readAPIResponse(res, 'Could not submit your offer.');
    if (!res.ok) throw new Error(data.error || 'Could not submit your offer.');
    showFeedback('request-list-feedback', data.message || 'Offer sent! Thank you for volunteering.', false);
    await loadBloodRequests();
    loadStats();
  } catch (err) {
    showFeedback('request-list-feedback', err.message || 'Could not submit your offer.', true);
  }
}

async function loadStats() {
  const bloodGrid = document.getElementById('stats-blood-grid');
  if (!bloodGrid) return;
  try {
    const res = await fetch('/api/stats');
    if (!res.ok) return;
    const stats = await res.json();

    const availEl = document.getElementById('stat-available-donors');
    const eligSub = document.getElementById('stat-eligible-sub');
    const openEl = document.getElementById('stat-open-requests');
    const critSub = document.getElementById('stat-critical-sub');
    const offersEl = document.getElementById('stat-total-offers');
    const fulfEl = document.getElementById('stat-fulfilled-requests');

    if (availEl) availEl.textContent = String(stats.available_donors ?? 0);
    if (eligSub) {
      eligSub.textContent = `${stats.eligible_donors ?? 0} ready · ${stats.resting_donors ?? 0} resting`;
    }
    if (openEl) openEl.textContent = String(stats.open_requests ?? 0);
    if (critSub) {
      critSub.textContent = `${stats.critical_open_requests ?? 0} critical · ${stats.urgent_open_requests ?? 0} urgent`;
    }
    if (offersEl) offersEl.textContent = String(stats.total_offers ?? 0);
    if (fulfEl) fulfEl.textContent = String(stats.fulfilled_requests ?? 0);

    const groups = ['A+', 'A-', 'B+', 'B-', 'AB+', 'AB-', 'O+', 'O-'];
    const counts = stats.blood_group_counts || {};
    const maxCount = Math.max(1, ...groups.map((g) => Number(counts[g] || 0)));

    bloodGrid.innerHTML = groups.map((group) => {
      const count = Number(counts[group] || 0);
      const pct = Math.round((count / maxCount) * 100);
      const lowClass = count === 0 ? ' supply-low' : '';
      return `
        <div class="supply-chip${lowClass}">
          <div class="supply-chip-top">
            <span>${escapeHTML(group)}</span>
            <span>${count}</span>
          </div>
          <div class="supply-bar-track">
            <div class="supply-bar-fill" style="width: ${pct}%"></div>
          </div>
        </div>
      `;
    }).join('');
  } catch (err) {
    console.warn('Could not load network stats:', err);
  }
}

function ensureMatchMap() {
  const mapEl = document.getElementById('match-map');
  if (!mapEl || typeof window.L === 'undefined') return null;
  if (!matchMap) {
    matchMap = window.L.map(mapEl).setView([23.8103, 90.4125], 7);
    window.L.tileLayer('https://{s}.tile.openstreetmap.org/{z}/{x}/{y}.png', {
      maxZoom: 18,
      attribution: '&copy; OpenStreetMap contributors',
    }).addTo(matchMap);
    matchMapLayer = window.L.layerGroup().addTo(matchMap);
  }
  return matchMap;
}

function updateMatchMapMarkers(donors, searchCoords, radiusKm) {
  const map = ensureMatchMap();
  const caption = document.getElementById('match-map-caption');
  if (!map || !matchMapLayer) return;
  matchMapLayer.clearLayers();

  const bounds = [];
  if (searchCoords) {
    window.L.circleMarker([searchCoords.lat, searchCoords.lng], {
      radius: 8,
      color: '#1d4ed8',
      fillColor: '#3b82f6',
      fillOpacity: 0.9,
    }).bindPopup('<strong>Your search location</strong>').addTo(matchMapLayer);

    window.L.circle([searchCoords.lat, searchCoords.lng], {
      radius: Number(radiusKm || 25) * 1000,
      color: '#2563eb',
      fillColor: '#93c5fd',
      fillOpacity: 0.12,
      weight: 1.5,
    }).addTo(matchMapLayer);
    bounds.push([searchCoords.lat, searchCoords.lng]);
  }

  let plotted = 0;
  (donors || []).forEach((d) => {
    if (typeof d.latitude !== 'number' || typeof d.longitude !== 'number') return;
    plotted += 1;
    const distLine = typeof d.distance_km === 'number' ? `<br>${d.distance_km} km away` : '';
    const statusLine = d.cooldown_active ? `<br>Resting (${d.days_until_ready}d left)` : '<br>Ready to donate';
    const phone = String(d.phone || '').trim();
    const phoneHref = phone.replace(/[^\d+]/g, '');
    const callHtml = phoneHref ? `<br><a href="tel:${escapeHTML(phoneHref)}">Call ${escapeHTML(phone)}</a>` : '';
    window.L.circleMarker([d.latitude, d.longitude], {
      radius: 8,
      color: d.cooldown_active ? '#b45309' : '#991b1b',
      fillColor: d.cooldown_active ? '#f59e0b' : '#dc2626',
      fillOpacity: 0.9,
    }).bindPopup(
      `<strong>${escapeHTML(d.name)}</strong> (${escapeHTML(d.blood_group)})<br>${escapeHTML(d.city)}${distLine}${statusLine}${callHtml}`
    ).addTo(matchMapLayer);
    bounds.push([d.latitude, d.longitude]);
  });

  if (bounds.length === 1) {
    map.setView(bounds[0], 12);
  } else if (bounds.length > 1) {
    map.fitBounds(bounds, { padding: [30, 30], maxZoom: 13 });
  }
  if (caption) {
    caption.textContent = plotted > 0
      ? `Showing ${plotted} donor pin${plotted === 1 ? '' : 's'} on OpenStreetMap.`
      : 'No matched donors have GPS pins saved yet — donors can add a pin under Become a Donor.';
  }
}

function captureBrowserLocation(onSuccess, statusElementId) {
  const statusEl = document.getElementById(statusElementId);
  if (!navigator.geolocation) {
    if (statusEl) statusEl.textContent = 'Geolocation is not supported by this browser.';
    return;
  }
  if (statusEl) statusEl.textContent = 'Detecting your GPS location…';
  navigator.geolocation.getCurrentPosition(
    (pos) => {
      const coords = {
        lat: Number(pos.coords.latitude.toFixed(5)),
        lng: Number(pos.coords.longitude.toFixed(5)),
      };
      onSuccess(coords);
      if (statusEl) statusEl.textContent = `GPS pinned (${coords.lat}, ${coords.lng})`;
    },
    (err) => {
      if (statusEl) statusEl.textContent = `Could not get GPS (${err.message}).`;
    },
    { enableHighAccuracy: true, timeout: 10000 }
  );
}

async function handleMatchSearch(e) {
  e.preventDefault();

  const bloodGroup = document.getElementById('match-blood-group').value;
  const city = document.getElementById('match-city').value.trim();
  const radius = document.getElementById('match-radius') ? document.getElementById('match-radius').value : '25';
  const includeResting = Boolean(document.getElementById('match-include-resting') && document.getElementById('match-include-resting').checked);
  const tbody = document.getElementById('matches-tbody');
  const summary = document.getElementById('match-results-summary');
  const submitButton = document.getElementById('find-matches-btn');
  const table = document.getElementById('matches-table');

  if (!bloodGroup) {
    showFeedback('match-feedback', 'Choose the patient’s blood group to search.', true);
    return;
  }

  const locationText = matchSearchCoords
    ? ` within ${radius} km of your GPS`
    : (city ? ' in ' + city : '');
  tbody.innerHTML = '<tr><td colspan="5" class="text-center text-muted">Searching compatible donor listings…</td></tr>';
  tbody.setAttribute('aria-busy', 'true');
  table.setAttribute('aria-busy', 'true');
  summary.textContent = 'Searching for compatible donors' + locationText + '…';
  submitButton.disabled = true;
  submitButton.textContent = 'Searching…';

  let url = '/api/matches?bloodGroup=' + encodeURIComponent(bloodGroup);
  if (city) url += '&city=' + encodeURIComponent(city);
  if (matchSearchCoords) {
    url += '&lat=' + encodeURIComponent(matchSearchCoords.lat) +
      '&lng=' + encodeURIComponent(matchSearchCoords.lng) +
      '&radius=' + encodeURIComponent(radius);
  }
  if (includeResting) url += '&includeResting=true';

  try {
    const res = await fetch(url);
    const data = await res.json();

    if (!res.ok) {
      showFeedback('match-feedback', data.error || 'Could not complete the donor search. Please try again.', true);
      summary.textContent = 'The search could not be completed. Please try again.';
      tbody.innerHTML = '<tr><td colspan="5" class="text-center text-muted">We could not load donor results.</td></tr>';
      return;
    }

    updateMatchMapMarkers(Array.isArray(data) ? data : [], matchSearchCoords, radius);

    if (!Array.isArray(data) || data.length === 0) {
      summary.textContent = 'No compatible donors found' + locationText + '. Try widening radius, another area, or posting a request.';
      tbody.innerHTML = '<tr><td colspan="5" class="text-center text-muted">No available donors compatible with <strong>' + escapeHTML(bloodGroup) + '</strong>' + escapeHTML(locationText) + '.</td></tr>';
      return;
    }

    tbody.innerHTML = data.map((d) => {
      const phone = String(d.phone || '').trim();
      const phoneHref = phone.replace(/[^\d+]/g, '');
      const email = String(d.email || '').trim();
      const emailHref = encodeURIComponent(email).replace(/%40/ig, '@');
      const contactLinks = [
        phoneHref ? '<a class="contact-action" href="tel:' + escapeHTML(phoneHref) + '">Call <span>' + escapeHTML(phone) + '</span></a>' : '',
        email ? '<a class="contact-action contact-action-secondary" href="mailto:' + emailHref + '">Email</a>' : '',
      ].filter(Boolean).join('');

      const distBadge = typeof d.distance_km === 'number'
        ? '<span class="badge badge-distance">' + escapeHTML(d.distance_km) + ' km</span>'
        : '';

      const statusBadge = d.cooldown_active
        ? '<span class="badge badge-resting" title="Next eligible: ' + escapeHTML(d.next_eligible_date || '') + '">Resting · ' + escapeHTML(d.days_until_ready) + 'd left</span>'
        : '<span class="badge ' + (d.availability ? 'badge-available' : 'badge-unavailable') + '">' +
            (d.availability ? 'Ready' : 'Unavailable') + '</span>';

      return '<tr>' +
        '<td><strong>' + escapeHTML(d.name) + '</strong><span class="match-donor-caption">Volunteer donor</span></td>' +
        '<td><span class="badge badge-blood">' + escapeHTML(d.blood_group) + '</span></td>' +
        '<td>' + escapeHTML(d.city) + distBadge + '</td>' +
        '<td><div class="match-contact-actions">' + (contactLinks || '<span class="text-muted">Contact details unavailable</span>') + '</div></td>' +
        '<td>' + statusBadge + '</td>' +
        '</tr>';
    }).join('');

    summary.textContent = data.length + ' compatible donor' + (data.length === 1 ? '' : 's') + ' found' + locationText + '.';
  } catch (err) {
    showFeedback('match-feedback', 'Unable to reach LifeLink right now. Please try again in a moment.', true);
    summary.textContent = 'The search could not be completed. Check your connection and try again.';
    tbody.innerHTML = '<tr><td colspan="5" class="text-center text-muted">Donor results are temporarily unavailable.</td></tr>';
  } finally {
    tbody.removeAttribute('aria-busy');
    table.removeAttribute('aria-busy');
    submitButton.disabled = false;
    submitButton.textContent = 'Find donors';
  }
}
// -------------------------------------------------------------
// 6. INITIALIZE EVENT LISTENERS ON PAGE LOAD
// -------------------------------------------------------------
document.addEventListener('DOMContentLoaded', () => {
  initThemeToggle();
  // Main navigation swaps the visible page and records the selected page in the URL hash.
  window.addEventListener('hashchange', updateAppPageFromHash);
  window.addEventListener('storage', (event) => {
    if (event.key === TOKEN_KEY) checkAuthAndLoadProfile();
  });
  document.getElementById('top-navigation').addEventListener('click', (event) => {
    const link = event.target.closest('[data-page-route]');
    if (link && window.location.hash === link.hash) {
      event.preventDefault();
      updateAppPageFromHash();
    }
  });
  if (!window.location.hash) {
    window.history.replaceState(null, '', '#find-donors');
  }
  updateAppPageFromHash();

  // Bind User Account forms and actions
  document.getElementById('login-form').addEventListener('submit', handleLoginSubmit);
  document.getElementById('register-form').addEventListener('submit', handleRegisterSubmit);
  document.getElementById('reg-profile-image').addEventListener('change', () => {
    handleProfileImageSelection('reg-profile-image', 'reg-profile-image-preview', 'reg-profile-image-empty', 'register-feedback');
  });
  document.getElementById('account-profile-image').addEventListener('change', () => {
    handleProfileImageSelection('account-profile-image', 'account-profile-image-preview', 'account-profile-image-empty', 'account-details-feedback');
  });
  document.getElementById('account-details-form').addEventListener('submit', handleAccountDetailsSubmit);
  document.getElementById('save-profile-picture-btn').addEventListener('click', handleProfilePictureSave);
  document.getElementById('logout-btn').addEventListener('click', handleLogout);
  document.getElementById('delete-account-btn')?.addEventListener('click', () => toggleDeleteAccountPanel(true));
  document.getElementById('cancel-delete-account-btn')?.addEventListener('click', () => toggleDeleteAccountPanel(false));
  document.getElementById('delete-account-panel')?.addEventListener('submit', handleDeleteAccountSubmit);
  document.getElementById('header-auth-btn').addEventListener('click', handleHeaderAuthClick);

  // Bind Donor, Request, and Match forms
  document.getElementById('donor-form').addEventListener('submit', handleDonorSubmit);
  document.getElementById('donor-unsubmit-btn').addEventListener('click', handleDonorUnsubmit);
  document.getElementById('my-request-list').addEventListener('click', handleRequestTableAction);
  document.getElementById('request-form').addEventListener('submit', handleRequestSubmit);
  document.getElementById('match-form').addEventListener('submit', handleMatchSearch);

  // Bind Blood Request filtering and sorting toolbar
  document.getElementById('filter-urgency').addEventListener('change', loadBloodRequests);
  document.getElementById('sort-requests').addEventListener('change', loadBloodRequests);
  document.getElementById('filter-request-status').addEventListener('change', loadBloodRequests);
  document.getElementById('requests-tbody').addEventListener('click', handleRequestTableAction);
  document.getElementById('request-edit-form').addEventListener('submit', handleRequestEditSubmit);
  document.getElementById('cancel-request-edit-btn').addEventListener('click', closeRequestEditForm);

  // Bind refresh buttons
  document.getElementById('refresh-donors-btn').addEventListener('click', loadDonors);
  document.getElementById('donor-directory-search').addEventListener('input', applyDonorDirectoryFilters);
  document.getElementById('donor-directory-blood-group').addEventListener('change', applyDonorDirectoryFilters);
  document.getElementById('refresh-requests-btn').addEventListener('click', loadBloodRequests);

  // Bind Stats refresh & GPS location buttons
  const refreshStatsBtn = document.getElementById('refresh-stats-btn');
  if (refreshStatsBtn) refreshStatsBtn.addEventListener('click', loadStats);

  const matchLocBtn = document.getElementById('match-use-location-btn');
  const matchClearLocBtn = document.getElementById('match-clear-location-btn');
  if (matchLocBtn) {
    matchLocBtn.addEventListener('click', () => {
      captureBrowserLocation((coords) => {
        matchSearchCoords = coords;
        if (matchClearLocBtn) matchClearLocBtn.hidden = false;
        const radius = document.getElementById('match-radius') ? document.getElementById('match-radius').value : '25';
        updateMatchMapMarkers([], matchSearchCoords, radius);
      }, 'match-gps-status');
    });
  }
  if (matchClearLocBtn) {
    matchClearLocBtn.addEventListener('click', () => {
      matchSearchCoords = null;
      matchClearLocBtn.hidden = true;
      const statusEl = document.getElementById('match-gps-status');
      if (statusEl) statusEl.textContent = 'GPS off (text location search)';
      updateMatchMapMarkers([], null, 25);
    });
  }

  const donorLocBtn = document.getElementById('donor-use-location-btn');
  if (donorLocBtn) {
    donorLocBtn.addEventListener('click', () => {
      captureBrowserLocation((coords) => {
        donorPinCoords = coords;
      }, 'donor-gps-status');
    });
  }

  const reqLocBtn = document.getElementById('req-use-location-btn');
  if (reqLocBtn) {
    reqLocBtn.addEventListener('click', () => {
      captureBrowserLocation((coords) => {
        requestPinCoords = coords;
      }, 'req-gps-status');
    });
  }

  // Check authentication session and load initial data
  checkAuthAndLoadProfile();
  loadDonors();
  loadBloodRequests();
  loadStats();
  window.setTimeout(() => {
    ensureMatchMap();
    if (matchMap) matchMap.invalidateSize();
  }, 100);

});
