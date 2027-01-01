// Command digest gives digests to results stored without one, such as seed
// data. With -resign-unkeyed, it instead replaces unkeyed digests that verify
// with ones made with the active key, for when a key is first configured. It is
// a maintenance tool, and is not part of the Intake service image.
//
// It reads DB_HOST, DB_PORT, DB_NAME, DB_USER, DB_PASSWORD, HASH_KEY and
// HASH_RETIRED_KEYS.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/url"
	"os"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/qmessentials/qmessentials/intake/digest"
	"github.com/qmessentials/qmessentials/intake/models"
	"github.com/qmessentials/qmessentials/intake/repositories"
)

func main() {
	resign := flag.Bool("resign-unkeyed", false, "re-sign verified unkeyed digests with HASH_KEY")
	flag.Parse()
	if err := run(context.Background(), *resign); err != nil {
		fmt.Fprintln(os.Stderr, "digest:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, resign bool) error {
	keys := digest.ParseKeys(os.Getenv)
	if resign && !keys.Keyed() {
		return errors.New("HASH_KEY must be set to re-sign")
	}
	dsn := url.URL{
		Scheme: "postgres", User: url.UserPassword(os.Getenv("DB_USER"), os.Getenv("DB_PASSWORD")),
		Host: net.JoinHostPort(os.Getenv("DB_HOST"), os.Getenv("DB_PORT")),
		Path: os.Getenv("DB_NAME"), RawQuery: "sslmode=disable",
	}
	db, err := pgxpool.New(ctx, dsn.String())
	if err != nil {
		return err
	}
	defer db.Close()
	samples := repositories.NewSampleRepositoryPG(db, keys)
	signed, err := samples.RewriteDigests(ctx, func(sample models.Sample) bool {
		if resign {
			return digest.Keys{}.VerifySample(sample) == digest.Verified
		}
		return sample.HashValue == digest.Unsigned
	})
	if err != nil {
		return err
	}
	fmt.Printf("signed %d samples\n", signed)
	results := repositories.NewTestResultRepositoryPG(db, keys)
	count, err := results.RewriteDigests(ctx, rewriter(keys, resign))
	if err != nil {
		return err
	}
	fmt.Printf("signed %d results\n", count)
	if err := results.EstablishBaseline(ctx); err != nil {
		return fmt.Errorf("establish result chain baseline: %w", err)
	}
	return nil
}

// rewriter chooses which results to sign. It never signs over a digest that
// does not verify.
func rewriter(keys digest.Keys, resign bool) func(models.TestResult) (string, bool, error) {
	return func(result models.TestResult) (string, bool, error) {
		selected := result.HashValue == digest.Unsigned
		if resign {
			selected = digest.Keys{}.VerifyTestResult(result) == digest.Verified
		}
		if !selected {
			return "", false, nil
		}
		signature, err := keys.SignTestResult(result)
		return signature, true, err
	}
}
