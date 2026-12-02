# Scan a TV linking QR from Arc

The web Link a Device form can scan the QR shown by a shared-link TV. Arc reads the camera
frame locally and uses the result to fill the two existing fields. The approver still
confirms the device. Manual entry is available if the camera is unavailable.

The form now uses the household profile picker for household approvals. Friends approve
their own profile. The API contract for existing clients is unchanged.

The scanner adds no camera, code or credential logging. Browser fixtures cover camera input,
explicit approval, household picker access, friend access and the previous per-server flow.
