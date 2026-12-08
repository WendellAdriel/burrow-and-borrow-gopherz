package commands

import (
	"context"
	"errors"
	"flag"

	"go.laravel.com/console"

	"app/battles"
)

// BattlesClear empties the battle history, so a balance change starts with a fresh record.
type BattlesClear struct {
	force bool
}

func (*BattlesClear) Name() string { return "battles:clear" }
func (*BattlesClear) Description() string {
	return "Delete every finished battle from the history, keeping the running one"
}

func (b *BattlesClear) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&b.force, "force", false, "Delete without asking, such as on Laravel Cloud")
}

func (b *BattlesClear) Run(ctx context.Context, c *console.Console) error {
	if !b.force {
		sure, err := c.Confirm(ctx, "Delete every finished battle from the history?", false)
		if err != nil {
			return err
		}
		if !sure {
			return errors.New("nothing deleted: confirm, or pass --force")
		}
	}

	deleted, err := battles.Clear(ctx)
	if err != nil {
		return err
	}
	c.Linef("Deleted %d finished battles. The running battle is kept.", deleted)

	return nil
}
