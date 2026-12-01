package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"fmt"
	"net/mail"
	"regexp"
	"strings"
)

var contactPhonePattern = regexp.MustCompile(`^\+?[0-9]{7,15}$`)

func normalizeContactPhone(value string) string {
	value = strings.NewReplacer(" ", "", "-", "", "(", "", ")", "").Replace(strings.TrimSpace(value))
	if !contactPhonePattern.MatchString(value) {
		return ""
	}
	return strings.TrimPrefix(value, "+")
}
func normalizeContactEmail(value string) string {
	value = strings.TrimSpace(value)
	addr, err := mail.ParseAddress(value)
	if err != nil || addr.Address != value || len(value) > 254 || strings.ContainsAny(value, "\r\n") {
		return ""
	}
	return strings.ToLower(value)
}
func (a *app) contactHash(kind, value string) []byte {
	if value == "" {
		return nil
	}
	h := hmac.New(sha256.New, a.historyKey)
	fmt.Fprintf(h, "bot-contact-v1\x00%s\x00%s", kind, value)
	return h.Sum(nil)
}
func (a *app) profileMenu(ctx context.Context, uid int64, title string) error {
	return a.sendPayload(ctx, map[string]interface{}{"chat_id": uid, "text": premiumHTML(title + "\n\nThese details are optional and visible to the bot administrators. You can update or remove them here. They are not identity-verified."), "parse_mode": "HTML", "protect_content": true, "reply_markup": map[string]interface{}{"keyboard": [][]map[string]interface{}{{{"text": "Share my phone", "request_contact": true}, {"text": "Set email"}}, {{"text": "Remove phone"}, {"text": "Remove email"}}, {{"text": "Home"}}}, "resize_keyboard": true}})
}
func (a *app) handleProfile(ctx context.Context, uid int64, text, phone string, contactUser int64) (bool, error) {
	command := ""
	if fields := strings.Fields(text); len(fields) > 0 {
		command = strings.ToLower(strings.Split(fields[0], "@")[0])
	}
	if text == "Contact details" || command == "/profile" {
		_, err := a.db.Exec(ctx, `UPDATE bot_users SET pending_profile='',pending_search='',pending_payment=false,pending_ref_order=NULL,pending_ref_value=NULL WHERE telegram_id=$1`, uid)
		if err != nil {
			return true, err
		}
		return true, a.profileMenu(ctx, uid, "Contact details")
	}
	var pending string
	if err := a.db.QueryRow(ctx, `SELECT pending_profile FROM bot_users WHERE telegram_id=$1`, uid).Scan(&pending); err != nil {
		return true, err
	}
	if phone != "" || contactUser != 0 {
		if contactUser != uid {
			return true, a.send(ctx, uid, "Please share your own Telegram contact using the Share my phone button.")
		}
		value := normalizeContactPhone(phone)
		if value == "" {
			return true, a.send(ctx, uid, "That phone number is invalid. Please try sharing it again.")
		}
		encrypted, err := a.encryptHistory(uid, 0, "contact-phone", value)
		if err != nil {
			return true, err
		}
		_, err = a.db.Exec(ctx, `UPDATE bot_users SET contact_phone=$2,contact_phone_hash=$3,pending_profile='' WHERE telegram_id=$1`, uid, encrypted, a.contactHash("phone", value))
		if err != nil {
			return true, err
		}
		return true, a.profileMenu(ctx, uid, "Phone saved")
	}
	switch text {
	case "Set email":
		_, err := a.db.Exec(ctx, `UPDATE bot_users SET pending_profile='email',pending_search='',pending_payment=false,pending_ref_order=NULL,pending_ref_value=NULL WHERE telegram_id=$1`, uid)
		if err != nil {
			return true, err
		}
		return true, a.send(ctx, uid, "Contact email\n\nSend the email address you want administrators to use, or /cancel. It will not be verified.")
	case "Remove phone", "Remove email":
		query := `UPDATE bot_users SET contact_phone=NULL,contact_phone_hash=NULL,pending_profile='' WHERE telegram_id=$1`
		if text == "Remove email" {
			query = `UPDATE bot_users SET contact_email=NULL,contact_email_hash=NULL,pending_profile='' WHERE telegram_id=$1`
		}
		if _, err := a.db.Exec(ctx, query, uid); err != nil {
			return true, err
		}
		return true, a.profileMenu(ctx, uid, "Contact detail removed")
	}
	if pending == "email" {
		if strings.HasPrefix(text, "/") || text == "Home" || text == "My account" || text == "Plans" || strings.HasPrefix(text, "Search ") || text == "History" || text == "Help" || text == "Support" || text == "Payment status" {
			_, err := a.db.Exec(ctx, `UPDATE bot_users SET pending_profile='' WHERE telegram_id=$1`, uid)
			return false, err
		}
		value := normalizeContactEmail(text)
		if value == "" {
			return true, a.send(ctx, uid, "Enter a valid email address, or send /cancel.")
		}
		encrypted, err := a.encryptHistory(uid, 0, "contact-email", value)
		if err != nil {
			return true, err
		}
		_, err = a.db.Exec(ctx, `UPDATE bot_users SET contact_email=$2,contact_email_hash=$3,pending_profile='' WHERE telegram_id=$1`, uid, encrypted, a.contactHash("email", value))
		if err != nil {
			return true, err
		}
		return true, a.profileMenu(ctx, uid, "Email saved")
	}
	return false, nil
}
