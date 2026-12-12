// The user that leasegate gets. It has the smallest role that works
// (docs/design.md section 12): it can manage users but cannot read any data.
const admin = db.getSiblingDB("admin");
admin.createRole({
  role: "leasegateAdmin",
  privileges: [
    {
      resource: { db: "", collection: "" },
      actions: [
        "createUser", "dropUser", "createRole", "dropRole",
        "grantRole", "revokeRole", "viewUser", "viewRole",
        "changeOwnPassword",
      ],
    },
    {
      resource: { cluster: true },
      actions: ["inprog", "killop", "invalidateUserCache"],
    },
  ],
  roles: [],
});
admin.createUser({ user: "leasegate", pwd: "leasegate", roles: ["leasegateAdmin"] });
