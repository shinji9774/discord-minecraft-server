package ingress

import (
	"context"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	lambdatypes "github.com/aws/aws-sdk-go-v2/service/lambda/types"
)

// WorkerInvoker は worker Lambda を非同期に呼ぶ。
type WorkerInvoker interface {
	InvokeAsync(ctx context.Context, payload []byte) error
}

// LambdaInvoker は Lambda の非同期呼び出し（InvocationType Event）で worker を呼ぶ。
type LambdaInvoker struct {
	client       *lambda.Client
	functionName string
}

func NewLambdaInvoker(client *lambda.Client, functionName string) *LambdaInvoker {
	return &LambdaInvoker{client: client, functionName: functionName}
}

func (l *LambdaInvoker) InvokeAsync(ctx context.Context, payload []byte) error {
	_, err := l.client.Invoke(ctx, &lambda.InvokeInput{
		FunctionName:   aws.String(l.functionName),
		InvocationType: lambdatypes.InvocationTypeEvent,
		Payload:        payload,
	})
	if err != nil {
		return fmt.Errorf("invoke worker: %w", err)
	}
	return nil
}
