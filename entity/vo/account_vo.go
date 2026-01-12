package vo

type AccountVo struct {
	UserId   string `json:"userId"`
	OpenId   string `json:"openId"`
	Level    int    `json:"level"`
	Integral int    `json:"integral"`
}