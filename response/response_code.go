package response

/**
定义返回值常量，便于前端处理
*/
// var Success = Response{0000,"OK"}
type Response struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
}

type DataResponse struct {
	Response
	Data interface{} `json:"data"`
}

var OK = Response{200, "OK"}
var ParsingError = 1000
var ParamError = 1001
var RespError = 1002

func Error(code int, msg string) Response {
	return Response{code, msg}
}
