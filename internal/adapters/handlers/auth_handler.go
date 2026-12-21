package handlers

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"goallet-api/internal/adapters/handlers/middleware"
	"goallet-api/internal/core/ports"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
	"google.golang.org/api/idtoken"
)

const googleOAuthStateCookie = "google_oauth_state"
const accessTokenLifetime = 24 * time.Hour

type GoogleAuthConfig struct {
	ClientID     string
	ClientSecret string
	RedirectURL  string
	CookieSecure bool
	FrontendURL  string
	Username     string
	Password     string
}

func (c GoogleAuthConfig) Validate() error {
	credentialsConfigured := c.Username != "" || c.Password != ""
	if credentialsConfigured && (c.Username == "" || c.Password == "") {
		return errors.New("AUTH_USERNAME y AUTH_PASSWORD deben configurarse juntos")
	}

	configured := c.ClientID != "" || c.ClientSecret != "" || c.RedirectURL != ""
	if !configured {
		return nil
	}
	if c.ClientID == "" || c.ClientSecret == "" || c.RedirectURL == "" {
		return errors.New("GOOGLE_CLIENT_ID, GOOGLE_CLIENT_SECRET y GOOGLE_REDIRECT_URL deben configurarse juntos")
	}
	if c.FrontendURL != "" {
		parsedFrontendURL, err := url.ParseRequestURI(c.FrontendURL)
		if err != nil || parsedFrontendURL.Host == "" ||
			(parsedFrontendURL.Scheme != "http" && parsedFrontendURL.Scheme != "https") {
			return errors.New("FRONTEND_URL debe ser una URL HTTP o HTTPS válida")
		}
	}
	return nil
}

type AuthHandler struct {
	googleConfig  GoogleAuthConfig
	sessions      ports.AuthSessionRepository
	oauthConfig   *oauth2.Config
	exchangeCode  func(context.Context, string) (*oauth2.Token, error)
	validateToken func(context.Context, string, string) (*idtoken.Payload, error)
	username      string
	password      string
}

func NewAuthHandler(sessions ports.AuthSessionRepository, configs ...GoogleAuthConfig) *AuthHandler {
	config := GoogleAuthConfig{}
	if len(configs) > 0 {
		config = configs[0]
	}

	oauthConfig := &oauth2.Config{
		ClientID:     config.ClientID,
		ClientSecret: config.ClientSecret,
		RedirectURL:  config.RedirectURL,
		Endpoint:     google.Endpoint,
		Scopes:       []string{"openid", "email", "profile"},
	}

	return &AuthHandler{
		googleConfig: config,
		sessions:     sessions,
		oauthConfig:  oauthConfig,
		exchangeCode: func(ctx context.Context, code string) (*oauth2.Token, error) {
			return oauthConfig.Exchange(ctx, code)
		},
		validateToken: idtoken.Validate,
		username:      config.Username,
		password:      config.Password,
	}
}

// RegistrarActividad godoc
// @Summary      Registrar actividad de la sesión actual
// @Tags         Autenticación
// @Security     BearerAuth
// @Success      204
// @Failure      401  {object}  map[string]string
// @Router       /auth/activity [post]
func (h *AuthHandler) RegistrarActividad(c *gin.Context) {
	c.Status(http.StatusNoContent)
}

// CerrarSesion godoc
// @Summary      Revocar la sesión actual
// @Tags         Autenticación
// @Security     BearerAuth
// @Success      204
// @Failure      500  {object}  map[string]string
// @Router       /auth/logout [post]
func (h *AuthHandler) CerrarSesion(c *gin.Context) {
	sessionID, ok := c.Get("session_id")
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "sesión de autenticación inválida"})
		return
	}

	id, ok := sessionID.(string)
	if !ok || id == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "sesión de autenticación inválida"})
		return
	}

	if err := h.sessions.Revoke(c.Request.Context(), id); err != nil {
		slog.Error("No se pudo revocar la sesión", "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "no se pudo cerrar la sesión"})
		return
	}

	c.Status(http.StatusNoContent)
}

// GenerarToken godoc
// @Summary      Generar token JWT de acceso
// @Description  Emite un token JWT firmado con HMAC-SHA256, válido por 24 horas y revocado tras 5 minutos sin actividad.
// @Tags         Autenticación
// @Accept       json
// @Produce      json
// @Success      200  {object}  map[string]string "Token generado exitosamente"
// @Failure      500  {object}  map[string]string "Error interno al firmar el token"
// @Security     BearerAuth
// @Router       /auth/token [post]
func (h *AuthHandler) GenerarToken(c *gin.Context) {
	var credentials struct {
		Username string `json:"usuario"`
		Password string `json:"password"`
	}

	if err := c.ShouldBindJSON(&credentials); err != nil ||
		credentials.Username == "" ||
		credentials.Password == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "usuario y contraseña son obligatorios"})
		return
	}

	validUsername := subtle.ConstantTimeCompare(
		[]byte(credentials.Username),
		[]byte(h.username),
	) == 1
	validPassword := subtle.ConstantTimeCompare(
		[]byte(credentials.Password),
		[]byte(h.password),
	) == 1
	if !validUsername || !validPassword {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "usuario o contraseña incorrectos"})
		return
	}

	h.respondWithJWT(c, credentials.Username, nil, "")
}

// GoogleLogin godoc
// @Summary      Iniciar autenticación con Google
// @Description  Redirige al usuario al consentimiento OAuth 2.0 de Google.
// @Tags         Autenticación
// @Produce      json
// @Success      302
// @Failure      500  {object}  map[string]string "Error interno"
// @Failure      503  {object}  map[string]string "Autenticación no configurada"
// @Router       /auth/google/login [get]
func (h *AuthHandler) GoogleLogin(c *gin.Context) {
	if !h.googleConfigured() {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "la autenticación con Google no está configurada"})
		return
	}

	state, err := generateOAuthState()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "no se pudo iniciar la autenticación con Google"})
		return
	}

	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(googleOAuthStateCookie, state, 600, "/", "", h.googleConfig.CookieSecure, true)
	c.Redirect(http.StatusFound, h.oauthConfig.AuthCodeURL(state))
}

// GoogleCallback godoc
// @Summary      Completar autenticación con Google
// @Description  Valida el código OAuth 2.0 y emite el JWT interno de Goallet.
// @Tags         Autenticación
// @Produce      json
// @Success      200  {object}  map[string]string "Token generado exitosamente"
// @Failure      400  {object}  map[string]string "Solicitud OAuth inválida"
// @Failure      401  {object}  map[string]string "Identidad de Google inválida"
// @Failure      502  {object}  map[string]string "Google no respondió correctamente"
// @Router       /auth/google/callback [get]
func (h *AuthHandler) GoogleCallback(c *gin.Context) {
	if !h.googleConfigured() {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "la autenticación con Google no está configurada"})
		return
	}

	if oauthError := c.Query("error"); oauthError != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "el usuario canceló o rechazó la autenticación con Google"})
		return
	}

	state := c.Query("state")
	expectedState, err := c.Cookie(googleOAuthStateCookie)
	if err != nil || subtle.ConstantTimeCompare([]byte(state), []byte(expectedState)) != 1 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "estado OAuth inválido"})
		return
	}

	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(googleOAuthStateCookie, "", -1, "/", "", h.googleConfig.CookieSecure, true)

	code := c.Query("code")
	if code == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "se requiere el código de autorización"})
		return
	}

	token, err := h.exchangeCode(c.Request.Context(), code)
	if err != nil || token == nil {
		slog.Error("No se pudo intercambiar el código de autorización con Google", "error", err)
		c.JSON(http.StatusBadGateway, gin.H{"error": "no se pudo intercambiar el código de autorización con Google"})
		return
	}

	rawIDToken, ok := token.Extra("id_token").(string)
	if !ok || rawIDToken == "" {
		c.JSON(http.StatusBadGateway, gin.H{"error": "Google no devolvió un identificador de usuario"})
		return
	}

	payload, err := h.validateToken(c.Request.Context(), rawIDToken, h.googleConfig.ClientID)
	if err != nil || payload == nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "el identificador de usuario de Google no es válido"})
		return
	}

	email, emailOK := payload.Claims["email"].(string)
	emailVerified, verifiedOK := payload.Claims["email_verified"].(bool)
	if !emailOK || !verifiedOK || !emailVerified || payload.Subject == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Google no devolvió una identidad de correo válida"})
		return
	}

	claims := map[string]any{
		"email": email,
		"name":  payload.Claims["name"],
	}
	h.respondWithJWT(c, payload.Subject, claims, h.googleConfig.FrontendURL)
}

func (h *AuthHandler) googleConfigured() bool {
	return h.googleConfig.ClientID != "" &&
		h.googleConfig.ClientSecret != "" &&
		h.googleConfig.RedirectURL != ""
}

func generateOAuthState() (string, error) {
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(bytes), nil
}

func (h *AuthHandler) respondWithJWT(c *gin.Context, subject string, extraClaims map[string]any, frontendURL string) {
	if h.sessions == nil {
		slog.Error("No se configuró el repositorio de sesiones")
		c.JSON(http.StatusInternalServerError, gin.H{"error": "no se pudo crear la sesión"})
		return
	}

	sessionID, err := generateSessionID()
	if err != nil {
		slog.Error("No se pudo generar el identificador de sesión", "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "no se pudo crear la sesión"})
		return
	}

	issuedAt := time.Now()
	expiresAt := issuedAt.Add(accessTokenLifetime)
	claims := jwt.MapClaims{
		"sub": subject,
		"jti": sessionID,
		"exp": expiresAt.Unix(),
		"iat": issuedAt.Unix(),
	}
	for key, value := range extraClaims {
		claims[key] = value
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	tokenString, err := token.SignedString(middleware.JwtSecret)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "no se pudo generar el token de acceso"})
		return
	}

	if err := h.sessions.Create(c.Request.Context(), sessionID, expiresAt); err != nil {
		slog.Error("No se pudo guardar la sesión de autenticación", "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "no se pudo crear la sesión"})
		return
	}

	if frontendURL != "" {
		c.Redirect(http.StatusTemporaryRedirect, frontendURL+"/auth/callback#token="+url.QueryEscape(tokenString))
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"token": tokenString,
		"tipo":  "Bearer",
		"exp":   "24 horas",
	})
}

func generateSessionID() (string, error) {
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(bytes), nil
}
