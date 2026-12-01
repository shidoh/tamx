package cli

import "github.com/spf13/cobra"

func newAdminCmd(deps Deps) *cobra.Command {
	cmd := &cobra.Command{Use: "admin", Short: "Administer users and groups (administrator token required)"}
	user := &cobra.Command{Use: "user", Short: "Manage users"}
	user.AddCommand(newAdminUserAddCmd(deps), newAdminUserTokenCmd(deps))
	member := &cobra.Command{Use: "member", Short: "Manage group members"}
	member.AddCommand(newAdminMemberCmd(deps, true), newAdminMemberCmd(deps, false))
	group := &cobra.Command{Use: "group", Short: "Manage groups"}
	group.AddCommand(newAdminGroupAddCmd(deps), member)
	cmd.AddCommand(user, group)
	return cmd
}

func newAdminUserAddCmd(deps Deps) *cobra.Command {
	var isAdmin bool
	cmd := &cobra.Command{
		Use:   "add NAME",
		Short: "Create a user; prints the token once",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := deps.open(clientTag)
			if err != nil {
				return err
			}
			ctx, cancel := call(cmd)
			defer cancel()
			token, err := s.c.AdminCreateUser(ctx, args[0], isAdmin)
			if err != nil {
				return err
			}
			return line(cmd, token)
		},
	}
	cmd.Flags().BoolVar(&isAdmin, "admin", false, "make the user an administrator")
	return cmd
}

func newAdminUserTokenCmd(deps Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "token NAME",
		Short: "Issue a new token for a user (the old one stops working); prints it once",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := deps.open(clientTag)
			if err != nil {
				return err
			}
			ctx, cancel := call(cmd)
			defer cancel()
			token, err := s.c.AdminRotateToken(ctx, args[0])
			if err != nil {
				return err
			}
			return line(cmd, token)
		},
	}
}

func newAdminGroupAddCmd(deps Deps) *cobra.Command {
	return &cobra.Command{
		Use:   "add NAME",
		Short: "Create a group",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := deps.open(clientTag)
			if err != nil {
				return err
			}
			ctx, cancel := call(cmd)
			defer cancel()
			if err := s.c.AdminCreateGroup(ctx, args[0]); err != nil {
				return err
			}
			return printf(cmd, "Group %s created.\n", args[0])
		},
	}
}

func newAdminMemberCmd(deps Deps, add bool) *cobra.Command {
	use, short, done := "remove GROUP USER", "Remove a user from a group", "Removed %s from %s.\n"
	if add {
		use, short, done = "add GROUP USER", "Add a user to a group", "Added %s to %s.\n"
	}
	return &cobra.Command{
		Use:   use,
		Short: short,
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := deps.open(clientTag)
			if err != nil {
				return err
			}
			ctx, cancel := call(cmd)
			defer cancel()
			group, user := args[0], args[1]
			if add {
				err = s.c.AdminAddMember(ctx, group, user)
			} else {
				err = s.c.AdminRemoveMember(ctx, group, user)
			}
			if err != nil {
				return err
			}
			return printf(cmd, done, user, group)
		},
	}
}
