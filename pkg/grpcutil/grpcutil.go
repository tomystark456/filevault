// Package grpcutil provides gRPC helpers for FileVault services.
// Authors: dyelubay, bsandykb
package grpcutil

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"os"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
)

const (
	UserIDKey   = "x-user-id"
	UsernameKey = "x-username"

	// DefaultMaxMsgSize is the gRPC send/recv limit (64 MiB). The std default is 4 MiB.
	DefaultMaxMsgSize = 64 << 20
)

func messageSizeOptions() []grpc.ServerOption {
	return []grpc.ServerOption{
		grpc.MaxRecvMsgSize(DefaultMaxMsgSize),
		grpc.MaxSendMsgSize(DefaultMaxMsgSize),
	}
}

func clientMessageSizeOptions() []grpc.DialOption {
	return []grpc.DialOption{
		grpc.WithDefaultCallOptions(
			grpc.MaxCallRecvMsgSize(DefaultMaxMsgSize),
			grpc.MaxCallSendMsgSize(DefaultMaxMsgSize),
		),
	}
}

func NewServerOptions(tlsEnabled bool, certFile, keyFile string) ([]grpc.ServerOption, error) {
	opts := messageSizeOptions()

	if !tlsEnabled {
		return opts, nil
	}

	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return nil, fmt.Errorf("load server cert: %w", err)
	}

	tlsConfig := &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
	}
	return append(opts, grpc.Creds(credentials.NewTLS(tlsConfig))), nil
}

func NewClientConn(addr string, tlsEnabled bool, certFile string) (*grpc.ClientConn, error) {
	opts := clientMessageSizeOptions()
	opts = append(opts,
		grpc.WithChainUnaryInterceptor(
			UnaryClientBearerInterceptor(),
			UnaryClientRetryInterceptor(3),
		),
	)
	if tlsEnabled {
		creds, err := loadClientCredentials(certFile)
		if err != nil {
			return nil, err
		}
		opts = append(opts, grpc.WithTransportCredentials(creds))
	} else {
		opts = append(opts, grpc.WithTransportCredentials(insecure.NewCredentials()))
	}
	return grpc.NewClient(addr, opts...)
}

func loadClientCredentials(certFile string) (credentials.TransportCredentials, error) {
	if certFile == "" {
		return credentials.NewTLS(&tls.Config{MinVersion: tls.VersionTLS12}), nil
	}

	caCert, err := os.ReadFile(certFile)
	if err != nil {
		return nil, fmt.Errorf("read ca cert: %w", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caCert) {
		return nil, fmt.Errorf("append ca cert failed")
	}
	return credentials.NewTLS(&tls.Config{
		RootCAs:    pool,
		MinVersion: tls.VersionTLS12,
	}), nil
}

func UserFromContext(ctx context.Context) (userID, username string, ok bool) {
	md, exists := metadata.FromIncomingContext(ctx)
	if !exists {
		return "", "", false
	}
	userIDs := md.Get(UserIDKey)
	if len(userIDs) == 0 {
		return "", "", false
	}
	usernames := md.Get(UsernameKey)
	username = ""
	if len(usernames) > 0 {
		username = usernames[0]
	}
	return userIDs[0], username, true
}

func ContextWithUser(ctx context.Context, userID, username string) context.Context {
	return metadata.AppendToOutgoingContext(ctx, UserIDKey, userID, UsernameKey, username)
}
