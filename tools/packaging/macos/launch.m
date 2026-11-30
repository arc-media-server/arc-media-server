#import <AppKit/AppKit.h>

@interface ArcLauncher : NSObject <NSApplicationDelegate>
@end

@implementation ArcLauncher {
    NSTask *_server;
    NSFileHandle *_serverInput;
    NSStatusItem *_statusItem;
    NSString *_dataPath;
    BOOL _stopping;
}

- (void)applicationDidFinishLaunching:(NSNotification *)notification {
    NSBundle *bundle = NSBundle.mainBundle;
    NSURL *binary = [bundle URLForAuxiliaryExecutable:@"ams"];
    NSURL *support = [NSFileManager.defaultManager URLsForDirectory:NSApplicationSupportDirectory
                                                          inDomains:NSUserDomainMask].firstObject;
    _dataPath = [support.path stringByAppendingPathComponent:@"Arc Media Server"];
    if (binary == nil) {
        [self showError:@"The server executable is missing. Reinstall Arc Media Server."];
        [NSApp terminate:nil];
        return;
    }

    // Finder supplies a minimal PATH. Keep the standard Homebrew locations available for FFmpeg.
    NSMutableDictionary *environment = [NSProcessInfo.processInfo.environment mutableCopy];
    NSString *path = environment[@"PATH"] ?: @"/usr/bin:/bin";
    environment[@"PATH"] = [path stringByAppendingString:@":/opt/homebrew/bin:/usr/local/bin"];
    NSPipe *input = [NSPipe pipe];
    _serverInput = input.fileHandleForWriting;
    _server = [[NSTask alloc] init];
    _server.executableURL = binary;
    _server.arguments = @[@"-data", _dataPath, @"-config", @"none", @"-stop-on-stdin-close"];
    _server.currentDirectoryURL = binary.URLByDeletingLastPathComponent;
    _server.environment = environment;
    _server.standardInput = input;
    _server.standardOutput = NSFileHandle.fileHandleWithNullDevice;
    _server.standardError = NSFileHandle.fileHandleWithNullDevice;
    __weak ArcLauncher *launcher = self;
    _server.terminationHandler = ^(NSTask *server) {
        dispatch_async(dispatch_get_main_queue(), ^{
            [launcher serverDidStop:server.terminationStatus];
        });
    };

    NSError *error;
    if (![_server launchAndReturnError:&error]) {
        [_serverInput closeFile];
        _server = nil;
        [self showError:error.localizedDescription];
        [NSApp terminate:nil];
        return;
    }

    _statusItem = [NSStatusBar.systemStatusBar statusItemWithLength:NSSquareStatusItemLength];
    NSImage *icon = [[NSImage alloc] initWithContentsOfURL:[bundle URLForResource:@"ArcMenu" withExtension:@"png"]];
    icon.size = NSMakeSize(18, 18);
    icon.template = YES;
    _statusItem.button.image = icon;
    _statusItem.button.toolTip = @"Arc Media Server";
    _statusItem.button.accessibilityLabel = @"Arc Media Server";

    NSMenu *menu = [[NSMenu alloc] init];
    NSMenuItem *open = [menu addItemWithTitle:@"Open Arc in browser" action:@selector(openBrowser:) keyEquivalent:@""];
    open.target = self;
    [menu addItem:NSMenuItem.separatorItem];
    NSMenuItem *quit = [menu addItemWithTitle:@"Quit Arc" action:@selector(quit:) keyEquivalent:@"q"];
    quit.target = self;
    _statusItem.menu = menu;
}

- (void)showError:(NSString *)message {
    NSAlert *alert = [[NSAlert alloc] init];
    alert.alertStyle = NSAlertStyleWarning;
    alert.messageText = @"Arc Media Server";
    alert.informativeText = message;
    [NSApp activateIgnoringOtherApps:YES];
    [alert runModal];
}

- (void)openBrowser:(id)sender {
    if (!_stopping) {
        [NSWorkspace.sharedWorkspace openURL:[NSURL URLWithString:@"http://127.0.0.1:8099"]];
    }
}

- (void)quit:(id)sender {
    [NSApp terminate:sender];
}

- (NSApplicationTerminateReply)applicationShouldTerminate:(NSApplication *)application {
    if (_server == nil) {
        return NSTerminateNow;
    }
    if (!_stopping) {
        _stopping = YES;
        _statusItem.button.enabled = NO;
        [_serverInput closeFile];
    }
    return NSTerminateLater;
}

- (void)serverDidStop:(int)status {
    _server = nil;
    if (status != 0) {
        [self showError:[NSString stringWithFormat:@"Arc stopped with exit code %d. Check the server logs in %@.",
                                                  status, [_dataPath stringByAppendingPathComponent:@"logs"]]];
    }
    if (_stopping) {
        [NSApp replyToApplicationShouldTerminate:YES];
    } else {
        [NSApp terminate:nil];
    }
}
@end

int main(void) {
    @autoreleasepool {
        NSApplication *application = NSApplication.sharedApplication;
        __attribute__((objc_precise_lifetime)) ArcLauncher *launcher = [[ArcLauncher alloc] init];
        application.delegate = launcher;
        [application run];
    }
    return 0;
}
