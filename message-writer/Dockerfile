FROM golang:1.27.5-alpine3.25@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build
WORKDIR /src/message-writer
COPY libs/go/go.mod libs/go/go.sum /src/libs/go/
COPY message-writer/go.mod message-writer/go.sum ./
RUN go mod download
COPY libs/go /src/libs/go
COPY message-writer ./
RUN CGO_ENABLED=0 go build -trimpath -o /service .

FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
COPY --from=build /service /service
ENTRYPOINT ["/service"]
