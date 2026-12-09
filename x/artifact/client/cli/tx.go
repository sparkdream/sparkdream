// Package cli holds the x/artifact transaction commands autocli cannot
// build.
package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/cosmos/cosmos-sdk/client"
	"github.com/cosmos/cosmos-sdk/client/flags"
	"github.com/cosmos/cosmos-sdk/client/tx"
	"github.com/spf13/cobra"

	"sparkdream/x/artifact/types"
)

const flagContentType = "content-type"

// GetTxCmd returns the transaction commands autocli cannot build: the ones
// that read a local file.
func GetTxCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:                        types.ModuleName,
		Short:                      fmt.Sprintf("%s transactions subcommands", types.ModuleName),
		DisableFlagParsing:         true,
		SuggestionsMinimumDistance: 2,
		RunE:                       client.ValidateCmd,
	}
	cmd.AddCommand(CmdInscribe())
	return cmd
}

// contentTypeOf names the content type of a file from its extension.
func contentTypeOf(path string) (string, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png":
		return types.ContentTypePNG, nil
	case ".jpg", ".jpeg":
		return types.ContentTypeJPEG, nil
	}
	return "", fmt.Errorf("cannot tell the content type of %s: pass --%s image/png or image/jpeg", path, flagContentType)
}

// inscribeMsg reads a local file and builds the message that inscribes it.
// A file the chain would refuse for its shape is refused here, naming what
// failed, before any gas is paid. The size is checked against the compiled
// ceiling only: the chain applies its max_inscription_bytes param.
func inscribeMsg(creator, path, contentType, license string) (*types.MsgInscribe, error) {
	if license != types.ContentLicense {
		return nil, fmt.Errorf("accepted-content-license must be %q: an inscription is dedicated to the public domain", types.ContentLicense)
	}
	// One byte past the ceiling is enough to know the file is too large,
	// so a file named by mistake is never read whole.
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, int64(types.HardMaxInscriptionBytes)+1))
	if err != nil {
		return nil, err
	}
	if contentType == "" {
		if contentType, err = contentTypeOf(path); err != nil {
			return nil, err
		}
	}
	if _, _, err := types.CheckInscription(contentType, data, types.HardMaxInscriptionBytes); err != nil {
		return nil, fmt.Errorf("%s cannot be inscribed: %w", path, err)
	}
	return &types.MsgInscribe{
		Creator:                creator,
		ContentType:            contentType,
		Data:                   data,
		AcceptedContentLicense: license,
	}, nil
}

// CmdInscribe stores a local image file on chain.
func CmdInscribe() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "inscribe [file] [accepted-content-license]",
		Short: "Store a PNG or JPEG file on chain as an inscription",
		Long: `Store a local image file on chain (MsgInscribe).

The file must be a PNG or JPEG inside the storage file profile: one still
image, no transparency, no metadata, no colour management, at most 2048
pixels a side and at most max_inscription_bytes long. A file outside it is
refused here, naming what failed. Re-encode the image first if it is.

The inscription is public and permanent: nobody can change, hide or delete
it, moderators included.
A fee per byte is burned. The image is dedicated to the public domain under
CC0 1.0: pass CC0-1.0 as accepted-content-license to say so. Name the
inscription from a class or token with the uri inscription:<id>.

A full-size inscription needs far more gas than the default: pass
--gas auto --gas-adjustment 1.3.`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			clientCtx, err := client.GetClientTxContext(cmd)
			if err != nil {
				return err
			}
			contentType, err := cmd.Flags().GetString(flagContentType)
			if err != nil {
				return err
			}
			msg, err := inscribeMsg(clientCtx.GetFromAddress().String(), args[0], contentType, args[1])
			if err != nil {
				return err
			}
			return tx.GenerateOrBroadcastTxCLI(clientCtx, cmd.Flags(), msg)
		},
	}
	cmd.Flags().String(flagContentType, "", "image/png or image/jpeg (default: from the file extension)")
	flags.AddTxFlagsToCmd(cmd)
	return cmd
}
