package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	cip "github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider"
	"github.com/aws/aws-sdk-go-v2/service/cognitoidentityprovider/types"

	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/repository"
	"github.com/nggerizo97/pqr-mpc-audit/backend-go/internal/security"
)

// IdentityProvider owns user credentials. Locally the Argon2id hash lives in
// the UserAccount; in AWS the credentials live in Cognito and the UserAccount
// id is the Cognito sub.
type IdentityProvider interface {
	// CreateLogin registers credentials. invite=true means the user must change
	// the temporary password at first sign-in (Cognito sends the invitation).
	CreateLogin(ctx context.Context, email, password string, invite bool) (userID, passwordHash string, err error)
	DeleteLogin(ctx context.Context, email string) error
	// DeleteLoginByID removes a user's credentials by user id (Cognito sub).
	DeleteLoginByID(ctx context.Context, userID string) error
	DisableLogin(ctx context.Context, email, userID string) error
	Name() string
}

// ErrLoginExists is returned when the identity store already has this email.
var ErrLoginExists = errors.New("login already exists")

// LocalIdentity stores Argon2id hashes in the UserAccount record.
type LocalIdentity struct{}

func (LocalIdentity) Name() string { return "local-argon2id" }

func (LocalIdentity) CreateLogin(_ context.Context, _, password string, _ bool) (string, string, error) {
	return repository.NewUserID(), security.HashPassword(password), nil
}
func (LocalIdentity) DeleteLogin(context.Context, string) error          { return nil }
func (LocalIdentity) DeleteLoginByID(context.Context, string) error      { return nil } // the hash lives in the UserAccount, purged with it
func (LocalIdentity) DisableLogin(context.Context, string, string) error { return nil }

// CognitoIdentity provisions users in the Amplify Auth user pool. Self sign-up
// is disabled on the pool; only this backend creates users.
type CognitoIdentity struct {
	Client     *cip.Client
	UserPoolID string
	ClientID   string
}

func (CognitoIdentity) Name() string { return "cognito" }

func (c CognitoIdentity) CreateLogin(ctx context.Context, email, password string, invite bool) (string, string, error) {
	in := &cip.AdminCreateUserInput{
		UserPoolId: aws.String(c.UserPoolID), Username: aws.String(email), TemporaryPassword: aws.String(password),
		UserAttributes: []types.AttributeType{
			{Name: aws.String("email"), Value: aws.String(email)},
			{Name: aws.String("email_verified"), Value: aws.String("true")},
		},
	}
	if !invite {
		in.MessageAction = types.MessageActionTypeSuppress
	}
	out, err := c.Client.AdminCreateUser(ctx, in)
	var exists *types.UsernameExistsException
	if errors.As(err, &exists) {
		return "", "", ErrLoginExists
	}
	if err != nil {
		return "", "", fmt.Errorf("cognito AdminCreateUser: %w", err)
	}
	sub := ""
	for _, a := range out.User.Attributes {
		if aws.ToString(a.Name) == "sub" {
			sub = aws.ToString(a.Value)
		}
	}
	if !invite { // the company admin chose this password at sign-up
		if _, err := c.Client.AdminSetUserPassword(ctx, &cip.AdminSetUserPasswordInput{
			UserPoolId: aws.String(c.UserPoolID), Username: aws.String(email), Password: aws.String(password), Permanent: true,
		}); err != nil {
			_ = c.DeleteLogin(ctx, email)
			return "", "", fmt.Errorf("cognito AdminSetUserPassword: %w", err)
		}
	}
	return sub, "", nil
}

func (c CognitoIdentity) DeleteLogin(ctx context.Context, email string) error {
	_, err := c.Client.AdminDeleteUser(ctx, &cip.AdminDeleteUserInput{UserPoolId: aws.String(c.UserPoolID), Username: aws.String(email)})
	return err
}

// DeleteLoginByID deletes the Cognito user; with email sign-in the username is the sub.
func (c CognitoIdentity) DeleteLoginByID(ctx context.Context, userID string) error {
	_, err := c.Client.AdminDeleteUser(ctx, &cip.AdminDeleteUserInput{UserPoolId: aws.String(c.UserPoolID), Username: aws.String(userID)})
	var nf *types.UserNotFoundException
	if errors.As(err, &nf) {
		return nil
	}
	return err
}

// DisableLogin uses the Cognito sub: with email sign-in the pool's username is the sub.
func (c CognitoIdentity) DisableLogin(ctx context.Context, _, userID string) error {
	_, err := c.Client.AdminDisableUser(ctx, &cip.AdminDisableUserInput{UserPoolId: aws.String(c.UserPoolID), Username: aws.String(userID)})
	return err
}

// PasswordToken performs an ADMIN_USER_PASSWORD_AUTH sign-in and returns the
// ID token (used only by the evaluator sandbox in AWS).
func (c CognitoIdentity) PasswordToken(ctx context.Context, email, password string) (string, error) {
	out, err := c.Client.AdminInitiateAuth(ctx, &cip.AdminInitiateAuthInput{
		UserPoolId: aws.String(c.UserPoolID), ClientId: aws.String(c.ClientID),
		AuthFlow:       types.AuthFlowTypeAdminUserPasswordAuth,
		AuthParameters: map[string]string{"USERNAME": email, "PASSWORD": password},
	})
	if err != nil {
		return "", err
	}
	if out.AuthenticationResult == nil {
		return "", errors.New("cognito: additional challenge required")
	}
	return aws.ToString(out.AuthenticationResult.IdToken), nil
}
