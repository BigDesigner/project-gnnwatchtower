# Operator-selected bootstrap credentials

The operator explicitly requested admin/admin and accepted installer responsibility for the known-default risk. Fresh empty user tables now receive a bcrypt-hashed admin password with mandatory password change. Existing users are neither reset nor rotated. No public credential endpoint, additional network path or privilege was introduced. The exception is recorded in the security contract. Predictable initial credentials remain an accepted takeover risk; they are not represented as secure or remediated. Runtime Docker volumes and existing operator passwords have not been modified by this source change.

## Docker verification

The image was rebuilt successfully. An isolated network-disabled container verified admin/admin login, mandatory first-password change (general API 403 before change), password change (general API 200 afterward), rejection of the previous admin password and successful new-password login. Restarting that test container with its temporary named data volume preserved the changed password; startup did not restore admin. The test container and temporary volume were removed.

At the operator's explicit request, the local application was reinstalled with fresh active data. Previous data/backups/logs and environment were copied to the git-ignored private-backup directory; previous active data was also retained in a private archive inside its original volume. The new active installation accepted admin/admin with mandatory password change, returned HTTPS healthy, and did not create a random initial-password file. The final application was left running with its default bootstrap password unchanged so the operator can complete first login.
