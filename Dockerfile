# Build the manager binary
FROM docker.io/golang:1.26 AS builder
ARG TARGETOS
ARG TARGETARCH
WORKDIR /workspace
# set GOPROXY to use the goproxy.cn to speed up the build
ENV GOPROXY='https://goproxy.cn,direct'
ENV GO111MODULE=on
# Copy the Go Modules manifests
COPY go.mod go.mod
COPY go.sum go.sum
# cache deps before building and copying source so that we don't need to re-download as much
# and so that source changes don't invalidate our downloaded layer
RUN go mod download
# Copy the go source
COPY pkg/        pkg/
COPY main.go     main.go

# Build the Go app.
# CGO_ENABLED=0 builds a statically linked binary.
# -ldflags="-w -s" reduces the size of the binary by stripping debugging information.
RUN CGO_ENABLED=0 GOOS=linux go build -a -ldflags="-w -s" -o k8s-usb-labeler .

#---- Final Stage ----
# Use a minimal base image for the final container.
# alpine is a good choice for its small size.
FROM alpine:latest

# Set the working directory.
WORKDIR /root/

# Copy the binary from the builder stage.
COPY --from=builder /workspace/k8s-usb-labeler .
# This container is designed to be run with Kubernetes,
# which will provide the necessary entrypoint configuration.
# However, we can set a default command.
CMD ["./k8s-usb-labeler"]
