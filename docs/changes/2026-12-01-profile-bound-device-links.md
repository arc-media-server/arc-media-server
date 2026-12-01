# Link a device to one household profile

An administrator can approve a per-server device code for one non-admin household profile
through the API. The device can use only that profile. A PIN-protected profile starts
locked and uses the existing PIN prompt, verification and rate limit. A profile without
a PIN opens immediately.

Locked devices still appear under their assigned profile in the administrator's device
list. Revoking the linked device or deleting its assigned profile ends its access. Existing
household-picker and friend links continue to use their original authorization flow. A
single code can now produce at most one approved device session across both approval routes.

This is the server-side foundation for shared TV pairing. The shared-code bridge, web
approval controls and native TV flow are separate from this change. Approval logs include
whether it was profile-bound, with no code, PIN or token.
