package identity

import "github.com/google/uuid"

type UserView struct {
	ID     uuid.UUID `json:"id"`
	Phone  string    `json:"phone"`
	Name   string    `json:"name"`
	Status string    `json:"status"`
}

type TokenPair struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token,omitempty"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
}

type AuthResponse struct {
	Tokens     TokenPair    `json:"tokens"`
	User       UserView     `json:"user"`
	BusinessID uuid.UUID    `json:"business_id"`
	Role       string       `json:"role"`
	Businesses []Membership `json:"businesses"`
}

type RegisterInput struct {
	Phone        string
	Password     string
	Name         string
	BusinessName string
	BusinessType string
	Platform     string
	AppVersion   string
	DeviceID     string
	IP           string
}

type LoginInput struct {
	Phone      string
	Password   string
	Platform   string
	AppVersion string
	DeviceID   string
	IP         string
}

type registerRequest struct {
	Phone        string `json:"phone"`
	Password     string `json:"password"`
	Name         string `json:"name"`
	BusinessName string `json:"business_name"`
	BusinessType string `json:"business_type"`
	DeviceID     string `json:"device_id"`
	Platform     string `json:"platform"`
	AppVersion   string `json:"app_version"`
}

type loginRequest struct {
	Phone      string `json:"phone"`
	Password   string `json:"password"`
	DeviceID   string `json:"device_id"`
	Platform   string `json:"platform"`
	AppVersion string `json:"app_version"`
}

type refreshRequest struct {
	RefreshToken string `json:"refresh_token"`
}

type otpRequest struct {
	Phone   string `json:"phone"`
	Purpose string `json:"purpose"`
}

type passwordResetRequest struct {
	Phone       string `json:"phone"`
	Code        string `json:"code"`
	NewPassword string `json:"new_password"`
}

type passwordChangeRequest struct {
	OldPassword string `json:"old_password"`
	NewPassword string `json:"new_password"`
}

type switchBusinessRequest struct {
	BusinessID string `json:"business_id"`
}

type addMemberRequest struct {
	Phone string `json:"phone"`
	Role  string `json:"role"`
}
