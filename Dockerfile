# Build stage
FROM --platform=$BUILDPLATFORM golang:1.27.5 AS builder

ARG TARGETOS
ARG TARGETARCH

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY VERSION *.go ./
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -ldflags="-s -w" -o /out/aprs-ftm-igate .

# Runtime stage
FROM alpine:3.25

RUN apk add --no-cache ca-certificates tzdata
# ENV TZ=Asia/Tokyo

WORKDIR /app
COPY --from=builder /out/aprs-ftm-igate /app/aprs-ftm-igate

ENTRYPOINT ["/app/aprs-ftm-igate"]
