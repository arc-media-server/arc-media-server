# Approve shared TV codes from Arc

Link a Device accepts both the existing per-server codes and shared codes. For a shared code,
look up the waiting TV, enter the verification code from its screen, and approve the access.
The owner explicitly chooses a household profile or the household picker. Friends approve
only their own profile. The friend invite page offers a browser-only path to Link a TV.

Arc hands the short-lived offer to the pairing service and issues the session directly to
the TV after checking the TV's signed challenge. The signature binds the challenge to its
request, offer and intended origin. One valid claim consumes the offer. A lost claim response
requires a new pairing. Offer state lasts for the current Arc process. Arc logs the approved
scope after a successful claim and excludes pairing credentials and public addresses.

This change is available for staging through the optional service URL. Native shared pairing,
the public service deployment, real-device validation and independent security review are
still required before public rollout.
