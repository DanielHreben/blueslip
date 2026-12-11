#import <AppKit/AppKit.h>
#import <UserNotifications/UserNotifications.h>

static NSString *const kShowLog = @"SHOW_LOG";
static NSString *const kCategory = @"BLUESLIP_REQUEST";

static void openLog(NSString *path) {
	if (path.length == 0) return;
	NSURL *editor = [NSURL fileURLWithPath:@"/System/Applications/TextEdit.app"];
	[[NSWorkspace sharedWorkspace] openURLs:@[[NSURL fileURLWithPath:path]]
	                   withApplicationAtURL:editor
	                          configuration:[NSWorkspaceOpenConfiguration configuration]
	                      completionHandler:nil];
}

static void quitSoon(int code, double seconds) {
	dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(seconds * NSEC_PER_SEC)), dispatch_get_main_queue(), ^{ exit(code); });
}

@interface BNDelegate : NSObject <UNUserNotificationCenterDelegate>
@end

@implementation BNDelegate
- (void)userNotificationCenter:(UNUserNotificationCenter *)c
    didReceiveNotificationResponse:(UNNotificationResponse *)r
             withCompletionHandler:(void (^)(void))done {
	NSString *action = r.actionIdentifier;
	if ([action isEqualToString:kShowLog] || [action isEqualToString:UNNotificationDefaultActionIdentifier]) {
		openLog(r.notification.request.content.userInfo[@"log"]);
	}
	done();
	quitSoon(0, 1);
}
- (void)userNotificationCenter:(UNUserNotificationCenter *)c
       willPresentNotification:(UNNotification *)n
         withCompletionHandler:(void (^)(UNNotificationPresentationOptions))done {
	done(UNNotificationPresentationOptionBanner | UNNotificationPresentationOptionList);
}
@end

static BNDelegate *gDelegate;

static UNUserNotificationCenter *setup(void) {
	[NSApplication sharedApplication];
	[NSApp setActivationPolicy:NSApplicationActivationPolicyAccessory];
	gDelegate = [BNDelegate new];
	UNUserNotificationCenter *center = [UNUserNotificationCenter currentNotificationCenter];
	center.delegate = gDelegate;
	UNNotificationAction *show = [UNNotificationAction actionWithIdentifier:kShowLog title:@"Show log" options:UNNotificationActionOptionForeground];
	UNNotificationCategory *cat = [UNNotificationCategory categoryWithIdentifier:kCategory actions:@[show] intentIdentifiers:@[] options:0];
	[center setNotificationCategories:[NSSet setWithObject:cat]];
	return center;
}

void bnPost(const char *title, const char *subtitle, const char *body, const char *log) {
	@autoreleasepool {
		UNUserNotificationCenter *center = setup();
		NSString *t = @(title), *s = @(subtitle), *b = @(body), *l = @(log);
		[center requestAuthorizationWithOptions:(UNAuthorizationOptionAlert | UNAuthorizationOptionSound)
		                      completionHandler:^(BOOL granted, NSError *err) {
			if (!granted) {
				fprintf(stderr, "blueslip-notify: notifications not allowed: %s\n", err ? err.localizedDescription.UTF8String : "denied");
				quitSoon(3, 0);
				return;
			}
			UNMutableNotificationContent *c = [UNMutableNotificationContent new];
			c.title = t; c.subtitle = s; c.body = b;
			c.categoryIdentifier = kCategory;
			c.userInfo = @{@"log": l};
			UNNotificationRequest *req = [UNNotificationRequest requestWithIdentifier:[[NSUUID UUID] UUIDString] content:c trigger:nil];
			[center addNotificationRequest:req withCompletionHandler:^(NSError *e) {
				if (e) fprintf(stderr, "blueslip-notify: %s\n", e.localizedDescription.UTF8String);
				quitSoon(e ? 4 : 0, 0.5);
			}];
		}];
		quitSoon(5, 60); // never linger
		[NSApp run];
	}
}

void bnCheck(void) {
	@autoreleasepool {
		UNUserNotificationCenter *center = setup();
		[center requestAuthorizationWithOptions:(UNAuthorizationOptionAlert | UNAuthorizationOptionSound)
		                      completionHandler:^(BOOL granted, NSError *err) {
			[center getNotificationSettingsWithCompletionHandler:^(UNNotificationSettings *s) {
				const char *state = s.authorizationStatus == UNAuthorizationStatusAuthorized ? "authorized"
				                  : s.authorizationStatus == UNAuthorizationStatusNotDetermined ? "not-determined" : "denied";
				printf("%s\n", state);
				fflush(stdout);
				quitSoon(0, 0);
			}];
		}];
		quitSoon(5, 55);
		[NSApp run];
	}
}

void bnRespond(void) {
	@autoreleasepool {
		setup();
		quitSoon(0, 20); // macOS delivers the click right after launch
		[NSApp run];
	}
}
