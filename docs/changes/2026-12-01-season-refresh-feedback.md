# Show season refresh completions on posters

After a manual show refresh, Arc briefly shows a checkmark on each season poster
whose episodes were updated. The checks appear in the order the posters are
displayed, including when the display order differs from the file order.
Reduced-motion settings remove the stagger.

The refresh response reports the seasons with saved episodes in the display
order for that request. Live indicators still show work while it is happening.
Fast refreshes and batched provider requests can finish between Activity polls,
so completion feedback comes from the successful response. Provider batching
and server timing stay the same.

An isolated browser fixture checks fast completion with an alternate display
order. No additional logging is needed.
