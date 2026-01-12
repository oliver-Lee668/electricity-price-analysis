package dto

import "electricity-price-analysis/utils"

type RegisterDto struct {
	ID               int    `json:"id"`
	Email            string `json:"email"`
	Phone            int    `json:"phone"`
	Password         string `json:"password"`
	VerificationCode string `json:"verificationCode"` // 楠岃瘉鐮�
	Level            int    `json:"level"`            // 浼氬憳绛夌骇
	Status           int    `json:"status"`
}

type LoginDto struct {
	Email       string `json:"email"`
	Phone       int    `json:"phone"`
	Password    string `json:"password"`
	CaptchaId   string `json:"captchaId"`
	CaptchaCode string `json:"captchaCode"`
}

type ResetPassowrdDto struct {
	Email            string `json:"email"`
	VerificationCode string `json:"verificationCode"` // 楠岃瘉鐮�
	Password         string `json:"password"`
}

type WechatLoginDto struct {
	Code     string `json:"code"`
	InviteId string `json:"inviteId"`
}

type BindEmailDto struct {
	UserId string `json:"userId"`
	Email  string `json:"email"`
}

type OpinionDto struct {
	ID      int    `json:"id"`
	UserId  string `json:"userId"`
	Opinion string `json:"opinion"`
}

func (input *RegisterDto) Validate() (string, bool) {
	if utils.IsEmpty(input.Email) {
		return "閭涓嶈兘涓虹┖", false
	}
	if utils.IsEmpty(input.Password) {
		return "瀵嗙爜涓嶈兘涓虹┖", false
	}
	if utils.IsEmpty(input.VerificationCode) {
		return "楠岃瘉鐮佷笉鑳戒负绌�", false
	}
	return "", true
}

func (input *LoginDto) Validate() (string, bool) {
	if utils.IsEmpty(input.Email) {
		return "閭涓嶈兘涓虹┖", false
	}
	if utils.IsEmpty(input.Password) {
		return "瀵嗙爜涓嶈兘涓虹┖", false
	}
	return "", true
}

func (input *ResetPassowrdDto) Validate() (string, bool) {
	if utils.IsEmpty(input.Email) {
		return "閭涓嶈兘涓虹┖", false
	}
	if utils.IsEmpty(input.Password) {
		return "瀵嗙爜涓嶈兘涓虹┖", false
	}
	if utils.IsEmpty(input.VerificationCode) {
		return "楠岃瘉鐮佷笉鑳戒负绌�", false
	}
	return "", true
}

func (input *WechatLoginDto) Validate() (string, bool) {
	if utils.IsEmpty(input.Code) {
		return "code鐮佷笉鑳戒负绌�", false
	}
	return "", true
}

func (input *BindEmailDto) Validate() (string, bool) {
	if utils.IsEmpty(input.UserId) {
		return "鐢ㄦ埛id涓嶈兘涓虹┖", false
	}
	if utils.IsEmpty(input.Email) {
		return "閭涓嶈兘涓虹┖", false
	}
	return "", true
}

func (input *OpinionDto) Validate() (string, bool) {
	if utils.IsEmpty(input.UserId) {
		return "鐢ㄦ埛id涓嶈兘涓虹┖", false
	}
	if utils.IsEmpty(input.Opinion) {
		return "鍙嶉鎰忚涓嶈兘涓虹┖", false
	}
	return "", true
}
