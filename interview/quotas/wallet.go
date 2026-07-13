package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	crand "crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"sync"
	"time"
)

const transferDomain = "defuse-ledger-transfer-v1"

type TransferRequest struct {
	From      string
	To        string
	Token     string
	Amount    uint64
	Nonce     uint64
	Deadline  time.Time
	PublicKey ed25519.PublicKey
	Signature []byte
}

type Ledger struct {
	mu          sync.Mutex
	chainID     string
	contractID  string
	balances    map[balanceKey]uint64
	accountKeys map[string]ed25519.PublicKey
	usedNonces  map[string]map[uint64][32]byte
	now         func() time.Time
}

type balanceKey struct {
	Account string
	Token   string
}

func NewLedger(chainID, contractID string) *Ledger {
	return &Ledger{
		chainID:     chainID,
		contractID:  contractID,
		balances:    make(map[balanceKey]uint64),
		accountKeys: make(map[string]ed25519.PublicKey),
		usedNonces:  make(map[string]map[uint64][32]byte),
		now:         time.Now,
	}
}

func (l *Ledger) RegisterAccountKey(account string, publicKey ed25519.PublicKey) error {
	if err := validateNearAccountID(account); err != nil {
		return fmt.Errorf("validate account: %w", err)
	}

	key, err := copyPublicKey(publicKey)
	if err != nil {
		return err
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	if existing, ok := l.accountKeys[account]; ok && !bytes.Equal(existing, key) {
		return errors.New("account key already registered")
	}

	l.accountKeys[account] = key
	return nil
}

func (l *Ledger) SetBalance(account, token string, amount uint64) error {
	if err := validateNearAccountID(account); err != nil {
		return fmt.Errorf("validate account: %w", err)
	}

	if token == "" {
		return errors.New("token is required")
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	l.balances[balanceKey{Account: account, Token: token}] = amount
	return nil
}

func (l *Ledger) Balance(account, token string) uint64 {
	l.mu.Lock()
	defer l.mu.Unlock()

	return l.balances[balanceKey{Account: account, Token: token}]
}

func (l *Ledger) Transfer(ctx context.Context, req TransferRequest) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("transfer canceled: %w", err)
	}

	if err := l.validateTransferRequest(req); err != nil {
		return err
	}

	payload, err := l.SigningPayload(req)
	if err != nil {
		return err
	}

	if !ed25519.Verify(req.PublicKey, payload, req.Signature) {
		return errors.New("invalid signature")
	}

	payloadHash := sha256.Sum256(payload)

	l.mu.Lock()
	defer l.mu.Unlock()

	if err := l.authorizeSenderLocked(req.From, req.PublicKey); err != nil {
		return err
	}

	nonces := l.usedNonces[req.From]
	if nonces == nil {
		nonces = make(map[uint64][32]byte)
		l.usedNonces[req.From] = nonces
	}

	if previousHash, ok := nonces[req.Nonce]; ok {
		if previousHash == payloadHash {
			return nil
		}

		return errors.New("nonce already used for a different transfer")
	}

	fromKey := balanceKey{Account: req.From, Token: req.Token}
	toKey := balanceKey{Account: req.To, Token: req.Token}

	fromBalance := l.balances[fromKey]
	if fromBalance < req.Amount {
		return errors.New("insufficient funds")
	}

	toBalance := l.balances[toKey]
	if math.MaxUint64-toBalance < req.Amount {
		return errors.New("receiver balance overflow")
	}

	l.balances[fromKey] = fromBalance - req.Amount
	l.balances[toKey] = toBalance + req.Amount
	nonces[req.Nonce] = payloadHash

	return nil
}

func (l *Ledger) validateTransferRequest(req TransferRequest) error {
	if err := validateNearAccountID(req.From); err != nil {
		return fmt.Errorf("validate from address: %w", err)
	}

	if err := validateNearAccountID(req.To); err != nil {
		return fmt.Errorf("validate to address: %w", err)
	}

	if req.From == req.To {
		return errors.New("self transfer is not allowed")
	}

	if req.Token == "" {
		return errors.New("token is required")
	}

	if req.Amount == 0 {
		return errors.New("amount must be positive")
	}

	if len(req.PublicKey) != ed25519.PublicKeySize {
		return errors.New("invalid public key")
	}

	if len(req.Signature) != ed25519.SignatureSize {
		return errors.New("invalid signature length")
	}

	if req.Deadline.IsZero() {
		return errors.New("deadline is required")
	}

	if !l.now().Before(req.Deadline) {
		return errors.New("transfer intent expired")
	}

	return nil
}

func (l *Ledger) authorizeSenderLocked(from string, publicKey ed25519.PublicKey) error {
	if isNearImplicitAccount(from) {
		if hex.EncodeToString(publicKey) != from {
			return errors.New("public key does not match implicit account")
		}

		return nil
	}

	expectedKey, ok := l.accountKeys[from]
	if !ok {
		return errors.New("sender public key is not registered")
	}

	if !bytes.Equal(expectedKey, publicKey) {
		return errors.New("public key is not authorized for sender")
	}

	return nil
}

func (l *Ledger) SigningPayload(req TransferRequest) ([]byte, error) {
	var buf bytes.Buffer

	writeString(&buf, transferDomain)
	writeString(&buf, l.chainID)
	writeString(&buf, l.contractID)
	writeString(&buf, req.From)
	writeString(&buf, req.To)
	writeString(&buf, req.Token)

	if err := binary.Write(&buf, binary.BigEndian, req.Amount); err != nil {
		return nil, err
	}

	if err := binary.Write(&buf, binary.BigEndian, req.Nonce); err != nil {
		return nil, err
	}

	if err := binary.Write(&buf, binary.BigEndian, req.Deadline.UnixNano()); err != nil {
		return nil, err
	}

	return buf.Bytes(), nil
}

func writeString(buf *bytes.Buffer, value string) {
	_ = binary.Write(buf, binary.BigEndian, uint32(len(value)))
	_, _ = buf.WriteString(value)
}

func validateNearAccountID(account string) error {
	if len(account) < 2 || len(account) > 64 {
		return errors.New("account length must be between 2 and 64")
	}

	previousSeparator := false

	for i := 0; i < len(account); i++ {
		ch := account[i]

		if isLowerAlnum(ch) {
			previousSeparator = false
			continue
		}

		if isAccountSeparator(ch) {
			if i == 0 || i == len(account)-1 {
				return errors.New("account cannot start or end with a separator")
			}

			if previousSeparator {
				return errors.New("account cannot contain consecutive separators")
			}

			previousSeparator = true
			continue
		}

		return fmt.Errorf("invalid account character %q", ch)
	}

	return nil
}

func isNearImplicitAccount(account string) bool {
	return len(account) == 64 && isLowerHex(account)
}

func isLowerHex(value string) bool {
	for i := 0; i < len(value); i++ {
		ch := value[i]
		if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f')) {
			return false
		}
	}

	return true
}

func isLowerAlnum(ch byte) bool {
	return (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9')
}

func isAccountSeparator(ch byte) bool {
	return ch == '.' || ch == '-' || ch == '_'
}

func copyPublicKey(publicKey ed25519.PublicKey) (ed25519.PublicKey, error) {
	if len(publicKey) != ed25519.PublicKeySize {
		return nil, errors.New("invalid public key")
	}

	key := make(ed25519.PublicKey, ed25519.PublicKeySize)
	copy(key, publicKey)

	return key, nil
}

func main2() {
	alicePublic, alicePrivate, err := ed25519.GenerateKey(crand.Reader)
	if err != nil {
		panic(err)
	}

	ledger := NewLedger("near-mainnet", "intents.near")

	if err := ledger.RegisterAccountKey("alice.near", alicePublic); err != nil {
		panic(err)
	}

	if err := ledger.SetBalance("alice.near", "USDC", 1_000); err != nil {
		panic(err)
	}

	if err := ledger.SetBalance("bob.near", "USDC", 100); err != nil {
		panic(err)
	}

	req := TransferRequest{
		From:      "alice.near",
		To:        "bob.near",
		Token:     "USDC",
		Amount:    250,
		Nonce:     1,
		Deadline:  time.Now().Add(time.Minute),
		PublicKey: alicePublic,
	}

	payload, err := ledger.SigningPayload(req)
	if err != nil {
		panic(err)
	}

	req.Signature = ed25519.Sign(alicePrivate, payload)

	if err := ledger.Transfer(context.Background(), req); err != nil {
		panic(err)
	}

	fmt.Println("after transfer")
	fmt.Println("alice:", ledger.Balance("alice.near", "USDC"))
	fmt.Println("bob:  ", ledger.Balance("bob.near", "USDC"))

	if err := ledger.Transfer(context.Background(), req); err != nil {
		panic(err)
	}

	fmt.Println("after idempotent retry")
	fmt.Println("alice:", ledger.Balance("alice.near", "USDC"))
	fmt.Println("bob:  ", ledger.Balance("bob.near", "USDC"))

	replay := req
	replay.Amount = 1

	payload, err = ledger.SigningPayload(replay)
	if err != nil {
		panic(err)
	}

	replay.Signature = ed25519.Sign(alicePrivate, payload)

	err = ledger.Transfer(context.Background(), replay)
	fmt.Println("replay with same nonce and different payload:", err)
}
