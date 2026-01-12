# 第一阶段：构建阶段
FROM golang:1.22.5 AS builder
WORKDIR /app
ENV GO111MODULE=on \
    GOPROXY=https://goproxy.cn,direct
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go build -ldflags="-s -w" -o webApp .

# 第二阶段：运行阶段
FROM ubuntu:latest
WORKDIR /home

RUN apt-get update && \
    apt-get install -y ca-certificates tzdata && \
    rm -rf /var/lib/apt/lists/*

# 设置时区为主机的时区（假设主机时区是 Asia/Shanghai）
ENV TZ=Asia/Shanghai
RUN ln -snf /usr/share/zoneinfo/$TZ /etc/localtime && echo $TZ > /etc/timezone

# 从构建阶段复制可执行文件
COPY --from=builder /app/webApp .

# 暴露端口
EXPOSE 8080 443

# 启动命令
CMD ["./webApp"]