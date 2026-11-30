#import <Foundation/Foundation.h>
#include <stdio.h>
#include <unistd.h>

int main(void) {
    @autoreleasepool {
        NSString *script = [[NSBundle mainBundle] pathForResource:@"Start Arc" ofType:@"command"];
        if (script == nil) {
            fputs("Arc startup command is missing. Reinstall Arc Media Server.\n", stderr);
            return 1;
        }
        execl("/usr/bin/open", "open", "-a", "Terminal", script.fileSystemRepresentation, (char *)NULL);
        perror("Could not open Terminal");
        return 1;
    }
}
