# 构建阶段: 纯静态编译 (glebarez/sqlite 是纯 Go 实现, 无需 CGO)
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/fileshare .

# 运行阶段
FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata
ENV TZ=Asia/Shanghai
WORKDIR /app
COPY --from=build /out/fileshare .
# 配置文件放进 data 卷, 与数据库/文件一起持久化
VOLUME /app/data
EXPOSE 8080
ENTRYPOINT ["/app/fileshare"]
CMD ["-config", "/app/data/config.yaml"]
