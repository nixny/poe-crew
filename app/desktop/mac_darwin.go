//go:build darwin && cgo

package main

// The Mac app's windows, overlay and menu bar icon in Cocoa (Objective-C below), the counterpart of
// webwin_windows.go and tray_windows.go. The Go side is in macapp_darwin.go.
//
// As on Windows, each window runs in its own child process ("-webwin app|dash|overlay -url …"): one WKWebView per
// process, so a page that hangs or crashes takes only its window with it. The main process shows the menu bar icon
// and holds the global keys.
//
//   - app and dash: normal windows (with a Dock icon while open), Edit menu so ⌘C/⌘V/⌘A work in the page
//   - overlay: borderless, transparent, above everything (also full-screen games and all Spaces), clicks pass
//     through to the game, never takes the focus
//   - all: sounds play without a click first; links that open a new window go to the default browser

/*
#cgo CFLAGS: -x objective-c -fobjc-arc -mmacosx-version-min=13.0
#cgo LDFLAGS: -framework Cocoa -framework WebKit -framework Carbon -mmacosx-version-min=13.0
#include <stdlib.h>
#include <string.h>
#include <dlfcn.h>
#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
#import <Carbon/Carbon.h>

extern void goMacHotkey(int id);
extern void goMacHotkeyUp(int id);
extern void goMacMenu(int cmd);
extern int goMacMenuState(void);
extern void goMacReopen(void);
extern void goMacOnMain(void);
extern int goMacCardWidth(char *word);
extern void goMacCardPlace(int mx, int my, int left, int top, int right, int bottom, int high, int w, int *x, double *y);

static NSString *nsstr(const char *s) { return s ? [NSString stringWithUTF8String:s] : @""; }

static NSWindow *crewWin;   // the one window of a window process
static BOOL crewIsMain;     // the main process (menu bar icon)

// crewWebURL: only a web address goes to the system. Anything else (smb:, file:, another app's scheme) would open a
// share, a file or a program because of a link somebody else wrote.
static BOOL crewWebURL(NSURL *u) {
	NSString *s = u.scheme.lowercaseString;
	return ([s isEqual:@"http"] || [s isEqual:@"https"]) && u.host.length > 0;
}
static int crewIsWeb(const char *s) { return crewWebURL([NSURL URLWithString:nsstr(s)]) ? 1 : 0; }

// Window of the overlay: never key or main, so the game keeps the focus.
@interface CrewOverlayWindow : NSWindow
@end
@implementation CrewOverlayWindow
- (BOOL)canBecomeKeyWindow { return NO; }
- (BOOL)canBecomeMainWindow { return NO; }
@end

// crewCardPlace puts the card's window beside the mouse, on the screen the mouse is on, and tells its page how far down that
// is. The mouse is looked at once for that. w: the page's width, 0 = nothing was asked.
static void crewCardPlace(int w) {
	if (w <= 0 || ![crewWin.contentView isKindOfClass:WKWebView.class]) return;
	NSPoint m = NSEvent.mouseLocation;
	NSScreen *sc = NSScreen.screens.firstObject;
	for (NSScreen *s in NSScreen.screens) if (NSMouseInRect(m, s.frame, NO)) sc = s;
	if (!sc) return;
	NSRect va = sc.visibleFrame;
	int x = 0;
	double y = 0;
	goMacCardPlace(m.x, NSMaxY(va) - m.y, NSMinX(va), 0, NSMaxX(va), va.size.height, sc.frame.size.height, w, &x, &y);
	[crewWin setFrame:NSMakeRect(x, NSMinY(va), w, va.size.height) display:NO];
	[(WKWebView *)crewWin.contentView evaluateJavaScript:[NSString stringWithFormat:@"cardAt(%.4f)", y] completionHandler:nil];
}

@interface CrewDelegate : NSObject <NSApplicationDelegate, WKNavigationDelegate, WKUIDelegate, NSMenuDelegate, WKScriptMessageHandler>
@property(assign) BOOL overlay;
@end

@implementation CrewDelegate
- (BOOL)applicationShouldTerminateAfterLastWindowClosed:(NSApplication *)s { return !crewIsMain && !self.overlay; }
- (BOOL)applicationShouldHandleReopen:(NSApplication *)s hasVisibleWindows:(BOOL)v {
	if (crewIsMain) goMacReopen();
	else if (crewWin && !self.overlay) [crewWin makeKeyAndOrderFront:nil];
	return NO;
}

// Links with target=_blank or window.open: in the default browser. That goes for the app's own overlay examples too:
// they need no key of this window's.
- (WKWebView *)webView:(WKWebView *)w createWebViewWithConfiguration:(WKWebViewConfiguration *)c
	forNavigationAction:(WKNavigationAction *)a windowFeatures:(WKWindowFeatures *)f {
	if (crewWebURL(a.request.URL)) [[NSWorkspace sharedWorkspace] openURL:a.request.URL];
	return nil;
}

// A clicked link to another site leaves the app page: open it in the browser instead. What is no web page (about:, blob:
// and data: are the page's own) is not followed at all.
- (void)webView:(WKWebView *)w decidePolicyForNavigationAction:(WKNavigationAction *)a
	decisionHandler:(void (^)(WKNavigationActionPolicy))done {
	NSURL *u = a.request.URL;
	NSString *host = u.host.lowercaseString ?: @"";
	BOOL local = [host isEqual:@"127.0.0.1"] || [host isEqual:@"localhost"] || [host isEqual:@"::1"];
	if (!crewWebURL(u) && ![@[@"about", @"blob", @"data"] containsObject:u.scheme.lowercaseString ?: @""]) {
		done(WKNavigationActionPolicyCancel);
		return;
	}
	if (a.navigationType == WKNavigationTypeLinkActivated && !local && crewWebURL(u)) {
		[[NSWorkspace sharedWorkspace] openURL:u];
		done(WKNavigationActionPolicyCancel);
		return;
	}
	done(WKNavigationActionPolicyAllow);
}

// The overlay must come back on its own: reload after a crash of the page or a failed load.
- (void)webViewWebContentProcessDidTerminate:(WKWebView *)w { [w reload]; }
- (void)webView:(WKWebView *)w didFailProvisionalNavigation:(WKNavigation *)n withError:(NSError *)e {
	if (!self.overlay) return;
	dispatch_after(dispatch_time(DISPATCH_TIME_NOW, 3 * NSEC_PER_SEC), dispatch_get_main_queue(), ^{ [w reload]; });
}

- (void)webView:(WKWebView *)w runJavaScriptAlertPanelWithMessage:(NSString *)m initiatedByFrame:(WKFrameInfo *)f
	completionHandler:(void (^)(void))done {
	NSAlert *al = [NSAlert new];
	al.messageText = m;
	[al runModal];
	done();
}
- (void)webView:(WKWebView *)w runJavaScriptConfirmPanelWithMessage:(NSString *)m initiatedByFrame:(WKFrameInfo *)f
	completionHandler:(void (^)(BOOL))done {
	NSAlert *al = [NSAlert new];
	al.messageText = m;
	[al addButtonWithTitle:@"OK"];
	[al addButtonWithTitle:NSLocalizedString(@"Cancel", nil)];
	done([al runModal] == NSAlertFirstButtonReturn);
}
- (void)webView:(WKWebView *)w runJavaScriptTextInputPanelWithPrompt:(NSString *)p defaultText:(NSString *)d
	initiatedByFrame:(WKFrameInfo *)f completionHandler:(void (^)(NSString *))done {
	NSAlert *al = [NSAlert new];
	al.messageText = p;
	NSTextField *t = [[NSTextField alloc] initWithFrame:NSMakeRect(0, 0, 260, 24)];
	t.stringValue = d ?: @"";
	al.accessoryView = t;
	[al addButtonWithTitle:@"OK"];
	[al addButtonWithTitle:NSLocalizedString(@"Cancel", nil)];
	done([al runModal] == NSAlertFirstButtonReturn ? t.stringValue : nil);
}
// <input type="file">: own sounds and pictures.
- (void)webView:(WKWebView *)w runOpenPanelWithParameters:(WKOpenPanelParameters *)p initiatedByFrame:(WKFrameInfo *)f
	completionHandler:(void (^)(NSArray<NSURL *> *))done {
	NSOpenPanel *op = [NSOpenPanel openPanel];
	op.allowsMultipleSelection = p.allowsMultipleSelection;
	op.canChooseDirectories = p.allowsDirectories;
	op.canChooseFiles = YES;
	[op beginSheetModalForWindow:w.window completionHandler:^(NSModalResponse r) {
		done(r == NSModalResponseOK ? op.URLs : nil);
	}];
}

// Menu of the menu bar icon, rebuilt each time it opens (language and overlay state may have changed).
- (void)menuNeedsUpdate:(NSMenu *)m {
	int st = goMacMenuState();
	BOOL de = (st & 1) != 0, ov = (st & 2) != 0;
	[m removeAllItems];
	NSMenuItem *it = [m addItemWithTitle:(de ? @"Fenster öffnen" : @"Open window") action:@selector(pick:) keyEquivalent:@""];
	it.target = self; it.tag = 1;
	it = [m addItemWithTitle:(de ? @"Overlay & Töne" : @"Overlay & sounds") action:@selector(pick:) keyEquivalent:@""];
	it.target = self; it.tag = 2; it.state = ov ? NSControlStateValueOn : NSControlStateValueOff;
	[m addItem:NSMenuItem.separatorItem];
	it = [m addItemWithTitle:(de ? @"Crew beenden" : @"Quit Crew") action:@selector(pick:) keyEquivalent:@""];
	it.target = self; it.tag = 3;
}
- (void)pick:(NSMenuItem *)it { goMacMenu((int)it.tag); }
// window.webkit.messageHandlers.crew, there only in the app's own windows:
// {haptic: "level" | "align" | "generic"} asks for a pulse on the trackpad for what the page just did (web/klick.js:
// a switch that changed, a slider's step, a result). Only a Force Touch trackpad under the finger gives one.
- (void)userContentController:(WKUserContentController *)u didReceiveScriptMessage:(WKScriptMessage *)m {
	if (self.overlay) { // the card of a copied item (itemcard.go)
		if ([m.body isKindOfClass:NSString.class]) crewCardPlace(goMacCardWidth((char *)((NSString *)m.body).UTF8String));
		return;
	}
	if (![m.body isKindOfClass:NSDictionary.class]) return;
	NSString *k = ((NSDictionary *)m.body)[@"haptic"];
	if (![k isKindOfClass:NSString.class]) return;
	NSHapticFeedbackPattern p = NSHapticFeedbackPatternGeneric;
	if ([k isEqualToString:@"level"]) p = NSHapticFeedbackPatternLevelChange;
	else if ([k isEqualToString:@"align"]) p = NSHapticFeedbackPatternAlignment;
	[[NSHapticFeedbackManager defaultPerformer] performFeedbackPattern:p performanceTime:NSHapticFeedbackPerformanceTimeNow];
}
@end

static CrewDelegate *crewDelegate;

// The menus of a normal window: Quit (closes this window), Edit (⌘C, ⌘V, ⌘X, ⌘A, ⌘Z in the page), Window.
static void crewMainMenu(void) {
	NSMenu *bar = [NSMenu new];
	NSMenuItem *appItem = [bar addItemWithTitle:@"" action:nil keyEquivalent:@""];
	NSMenu *appMenu = [NSMenu new];
	[appMenu addItemWithTitle:@"Hide" action:@selector(hide:) keyEquivalent:@"h"];
	[appMenu addItem:NSMenuItem.separatorItem];
	[appMenu addItemWithTitle:@"Close" action:@selector(terminate:) keyEquivalent:@"q"];
	appItem.submenu = appMenu;
	NSMenuItem *editItem = [bar addItemWithTitle:@"Edit" action:nil keyEquivalent:@""];
	NSMenu *edit = [[NSMenu alloc] initWithTitle:@"Edit"];
	[edit addItemWithTitle:@"Undo" action:@selector(undo:) keyEquivalent:@"z"];
	[edit addItemWithTitle:@"Redo" action:@selector(redo:) keyEquivalent:@"Z"];
	[edit addItem:NSMenuItem.separatorItem];
	[edit addItemWithTitle:@"Cut" action:@selector(cut:) keyEquivalent:@"x"];
	[edit addItemWithTitle:@"Copy" action:@selector(copy:) keyEquivalent:@"c"];
	[edit addItemWithTitle:@"Paste" action:@selector(paste:) keyEquivalent:@"v"];
	[edit addItemWithTitle:@"Select All" action:@selector(selectAll:) keyEquivalent:@"a"];
	editItem.submenu = edit;
	NSMenuItem *winItem = [bar addItemWithTitle:@"Window" action:nil keyEquivalent:@""];
	NSMenu *win = [[NSMenu alloc] initWithTitle:@"Window"];
	[win addItemWithTitle:@"Minimize" action:@selector(performMiniaturize:) keyEquivalent:@"m"];
	[win addItemWithTitle:@"Close" action:@selector(performClose:) keyEquivalent:@"w"];
	winItem.submenu = win;
	NSApp.mainMenu = bar;
	NSApp.windowsMenu = win;
}

// crewDashIcon gives the dashboard's Dock icon a badge (a chart on royal blue, --acc in crew.css), so it is told apart
// from the app window's: both are processes of the same bundle, with the same icon and name.
static void crewDashIcon(void) {
	NSImage *base = NSApp.applicationIconImage;
	if (!base) return;
	NSSize sz = NSMakeSize(512, 512);
	NSImage *img = [NSImage imageWithSize:sz flipped:NO drawingHandler:^BOOL(NSRect r) {
		[base drawInRect:r];
		CGFloat d = r.size.width * 0.42, m = r.size.width * 0.04;
		NSRect c = NSMakeRect(NSMaxX(r) - d - m, m, d, d);
		[[NSColor colorWithSRGBRed:4/255.0 green:6/255.0 blue:26/255.0 alpha:1] setFill]; // --bg ring
		[[NSBezierPath bezierPathWithOvalInRect:NSInsetRect(c, -d * 0.06, -d * 0.06)] fill];
		[[NSColor colorWithSRGBRed:61/255.0 green:107/255.0 blue:255/255.0 alpha:1] setFill]; // --acc
		[[NSBezierPath bezierPathWithOvalInRect:c] fill];
		NSImageSymbolConfiguration *cf = [[NSImageSymbolConfiguration configurationWithPointSize:d * 0.5
			weight:NSFontWeightBold] configurationByApplyingConfiguration:
			[NSImageSymbolConfiguration configurationWithPaletteColors:@[NSColor.whiteColor]]];
		NSImage *sym = [[NSImage imageWithSystemSymbolName:@"chart.bar.fill" accessibilityDescription:nil]
			imageWithSymbolConfiguration:cf];
		if (sym) {
			NSSize s = sym.size;
			[sym drawInRect:NSMakeRect(NSMidX(c) - s.width / 2, NSMidY(c) - s.height / 2, s.width, s.height)];
		}
		return YES;
	}];
	NSApp.applicationIconImage = img;
}

// Page areas of the app window (winsize.go): the one it opens in, and the limits it can be dragged between.
typedef struct { int stdW, stdH, minW, minH, maxW, maxH; } crewSizes;

// crewScreen is the size of the screen the overlay is on.
static void crewScreen(int *w, int *h) {
	NSScreen *sc = NSScreen.screens.firstObject ?: NSScreen.mainScreen;
	*w = sc.frame.size.width;
	*h = sc.frame.size.height;
}

// crewRunWindow shows url in a window of the given kind and returns when the window process ends.
// overlay: size in percent (50–200) and side (1 = left edge, 2 = centre, else right edge). app: its sizes.
// ov: a window over the game; with a pageW it is that wide and in the middle (craftmenu.go). tool: the title of a tool's window
// ("" for the others); pageW, pageH: the page area the dashboard or a tool opens in (tools.go).
static void crewRunWindow(const char *kind, const char *url, BOOL ov, int size, int side, crewSizes app, const char *tool, int pageW, int pageH, int devtools) {
	@autoreleasepool {
		NSString *k = nsstr(kind);
		BOOL dash = [k isEqual:@"dash"], tl = strlen(tool) > 0;
		[NSApplication sharedApplication];
		[NSApp setActivationPolicy:(ov ? NSApplicationActivationPolicyAccessory : NSApplicationActivationPolicyRegular)];
		if (dash) crewDashIcon();
		crewDelegate = [CrewDelegate new];
		crewDelegate.overlay = ov;
		NSApp.delegate = crewDelegate;

		WKWebViewConfiguration *cfg = [WKWebViewConfiguration new];
		if (!ov || [k isEqual:@"card"]) [cfg.userContentController addScriptMessageHandler:crewDelegate name:@"crew"];
		cfg.mediaTypesRequiringUserActionForPlayback = WKAudiovisualMediaTypeNone; // sounds without a click
		if (@available(macOS 14.0, *)) cfg.preferences.inactiveSchedulingPolicy = WKInactiveSchedulingPolicyNone; // never slowed down in the background

		NSScreen *sc = NSScreen.screens.firstObject ?: NSScreen.mainScreen; // the screen with the menu bar, where the game usually runs
		NSRect va = sc.visibleFrame;
		if (ov) {
			// A column along the chosen side or in the middle, as high as the screen below the menu bar (like Windows).
			CGFloat w = MIN(420.0 * size / 100.0 + 16, va.size.width);
			CGFloat x = side == 1 ? va.origin.x + 8 : side == 2 ? round(NSMidX(va) - w / 2) : NSMaxX(va) - w - 8;
			if (pageW > 0) {
				w = pageW;
				x = round(NSMidX(va) - w / 2);
			}
			crewWin = [[CrewOverlayWindow alloc] initWithContentRect:NSMakeRect(x, va.origin.y, w, va.size.height)
				styleMask:NSWindowStyleMaskBorderless backing:NSBackingStoreBuffered defer:NO];
			crewWin.opaque = NO;
			crewWin.backgroundColor = NSColor.clearColor;
			crewWin.hasShadow = NO;
			crewWin.ignoresMouseEvents = YES; // clicks go through to the game
			crewWin.level = NSScreenSaverWindowLevel;
			crewWin.collectionBehavior = NSWindowCollectionBehaviorCanJoinAllSpaces | NSWindowCollectionBehaviorStationary |
				NSWindowCollectionBehaviorFullScreenAuxiliary | NSWindowCollectionBehaviorIgnoresCycle;
		} else {
			// The page area the app's pages need without scrolling (two columns in crew.css from 900 px on), like on
			// Windows; the dashboard's pages are wide. Always this size and centred at the start, never a size
			// remembered from last time; smaller screens get as much as fits. Both can be dragged larger and
			// smaller, the app window only between its limits (winsize.go).
			NSWindowStyleMask mask = NSWindowStyleMaskTitled | NSWindowStyleMaskClosable |
				NSWindowStyleMaskMiniaturizable | NSWindowStyleMaskResizable;
			NSRect bar = [NSWindow frameRectForContentRect:NSMakeRect(0, 0, 100, 100) styleMask:mask];
			CGFloat w = dash || tl ? pageW : app.stdW, h = dash || tl ? pageH : app.stdH;
			w = MIN(w, va.size.width - (bar.size.width - 100));
			h = MIN(h, va.size.height - (bar.size.height - 100)); // room for the title bar
			NSRect fr = [NSWindow frameRectForContentRect:NSMakeRect(0, 0, w, h) styleMask:mask];
			fr.origin = NSMakePoint(round(NSMidX(va) - fr.size.width / 2), round(NSMidY(va) - fr.size.height / 2));
			crewWin = [[NSWindow alloc] initWithContentRect:[NSWindow contentRectForFrameRect:fr styleMask:mask]
				styleMask:mask backing:NSBackingStoreBuffered defer:NO];
			crewWin.title = dash ? @"Crew – Dashboard" : tl ? [@"Crew – " stringByAppendingString:nsstr(tool)] : @"Crew";
			if (dash || tl) {
				crewWin.minSize = NSMakeSize(560, 480); // narrower, the page's header does not fit
			} else {
				crewWin.contentMinSize = NSMakeSize(MIN(app.minW, w), MIN(app.minH, h)); // never more than the screen gives
				crewWin.contentMaxSize = NSMakeSize(app.maxW, app.maxH);
				// The green button zooms to the largest size that fits and back. Full screen would go past the limit.
				crewWin.collectionBehavior = NSWindowCollectionBehaviorFullScreenNone;
			}
			crewMainMenu();
		}
		crewWin.releasedWhenClosed = NO;

		WKWebView *wv = [[WKWebView alloc] initWithFrame:crewWin.contentView.bounds configuration:cfg];
		wv.autoresizingMask = NSViewWidthSizable | NSViewHeightSizable;
		wv.navigationDelegate = crewDelegate;
		wv.UIDelegate = crewDelegate;
		if (ov) {
			[wv setValue:@NO forKey:@"drawsBackground"]; // transparent page background
			wv.underPageBackgroundColor = NSColor.clearColor;
		} else {
			// The app's dark ground (#04061A) from the first moment (design §48): a window and a web view are white
			// until the page has drawn its first picture, and that flashed when the dashboard opened.
			NSColor *bg = [NSColor colorWithSRGBRed:4 / 255.0 green:6 / 255.0 blue:26 / 255.0 alpha:1];
			crewWin.backgroundColor = bg;
			[wv setValue:@NO forKey:@"drawsBackground"];
			wv.underPageBackgroundColor = bg;
		}
		if (devtools) {
			if (@available(macOS 13.3, *)) wv.inspectable = YES; // Safari → Develop
		}
		crewWin.contentView = wv;
		NSURL *u = [NSURL URLWithString:nsstr(url)];
		if (u) [wv loadRequest:[NSURLRequest requestWithURL:u]];
		if (ov) {
			[crewWin orderFrontRegardless];
		} else {
			[crewWin makeKeyAndOrderFront:nil];
			[NSApp activateIgnoringOtherApps:YES];
		}
		[NSApp run];
	}
}

// crewHelpers names the processes the system's web view runs for this window: WebContent, GPU, Networking (0: none
// now). WebKit knows them only under names that are not public, so each is asked for only where it still exists.
static void crewHelpers(int *out) {
	dispatch_sync(dispatch_get_main_queue(), ^{
		if (![crewWin.contentView isKindOfClass:WKWebView.class]) return;
		WKWebView *wv = (WKWebView *)crewWin.contentView;
		NSArray *who = @[wv, wv, wv.configuration.websiteDataStore];
		NSArray *name = @[@"_webProcessIdentifier", @"_gpuProcessIdentifier", @"_networkProcessIdentifier"];
		for (int i = 0; i < 3; i++) {
			SEL s = NSSelectorFromString(name[i]);
			if ([who[i] respondsToSelector:s]) out[i] = ((int (*)(id, SEL))[who[i] methodForSelector:s])(who[i], s);
		}
	});
}

// crewFront brings the window of this process to the front (a second start, or the app asks for its window).
static void crewFront(void) {
	dispatch_async(dispatch_get_main_queue(), ^{
		if (!crewWin || crewDelegate.overlay) return;
		if (crewWin.miniaturized) [crewWin deminiaturize:nil];
		[NSApp activateIgnoringOtherApps:YES];
		[crewWin makeKeyAndOrderFront:nil];
		[crewWin orderFrontRegardless];
	});
}

// ── Main process: menu bar icon and global keys ──

static NSStatusItem *crewItem;
static EventHotKeyRef crewKeys[32];

static OSStatus crewHotkeyEvent(EventHandlerCallRef h, EventRef e, void *u) {
	EventHotKeyID id;
	GetEventParameter(e, kEventParamDirectObject, typeEventHotKeyID, NULL, sizeof(id), NULL, &id);
	if (GetEventKind(e) == kEventHotKeyReleased) goMacHotkeyUp((int)id.id);
	else goMacHotkey((int)id.id);
	return noErr;
}

// crewMainInit makes the menu bar icon (a PNG, shown 18 points high) and gets ready for global keys.
static void crewMainInit(const void *png, int n) {
	crewIsMain = YES;
	[NSApplication sharedApplication];
	[NSApp setActivationPolicy:NSApplicationActivationPolicyAccessory]; // no Dock icon, only the menu bar
	crewDelegate = [CrewDelegate new];
	NSApp.delegate = crewDelegate;
	crewItem = [NSStatusBar.systemStatusBar statusItemWithLength:NSSquareStatusItemLength];
	NSImage *img = [[NSImage alloc] initWithData:[NSData dataWithBytes:png length:n]];
	img.size = NSMakeSize(18, 18);
	crewItem.button.image = img;
	crewItem.button.toolTip = @"Crew";
	NSMenu *m = [NSMenu new];
	m.delegate = crewDelegate;
	crewItem.menu = m;
	EventTypeSpec spec[] = {{kEventClassKeyboard, kEventHotKeyPressed}, {kEventClassKeyboard, kEventHotKeyReleased}};
	InstallApplicationEventHandler(NewEventHandlerUPP(crewHotkeyEvent), 2, spec, NULL, NULL);
}

static void crewMainRun(void) { [NSApp run]; }

// crewHotkey registers a global key (Carbon key code and modifiers) in a slot; 0 if another app holds it.
static int crewHotkey(int slot, int id, int code, int mods) {
	if (slot < 0 || slot >= 32) return 0;
	if (crewKeys[slot]) { UnregisterEventHotKey(crewKeys[slot]); crewKeys[slot] = NULL; }
	EventHotKeyID hk = {'PCRW', (UInt32)id};
	return RegisterEventHotKey(code, mods, hk, GetApplicationEventTarget(), 0, &crewKeys[slot]) == noErr;
}

// crewPickFile shows the system's dialog for one file (main thread) and returns its path (malloc'd, for Go to
// free), or NULL when the player cancelled.
static char *crewPickFile(const char *title, const char *startDir) {
	@autoreleasepool {
		[NSApp activateIgnoringOtherApps:YES]; // the menu bar app has no window of its own: bring the dialog forward
		NSOpenPanel *op = [NSOpenPanel openPanel];
		op.canChooseFiles = YES;
		op.canChooseDirectories = NO;
		op.allowsMultipleSelection = NO;
		op.message = nsstr(title);
		op.title = nsstr(title);
		NSString *dir = nsstr(startDir);
		if (dir.length) op.directoryURL = [NSURL fileURLWithPath:dir isDirectory:YES];
		if ([op runModal] != NSModalResponseOK || op.URLs.count == 0) return NULL;
		return strdup(op.URLs.firstObject.path.fileSystemRepresentation);
	}
}

// crewTrash moves a file or folder to the Trash; NULL when done, else the error text (malloc'd, for Go to free).
static char *crewTrash(const char *path) {
	@autoreleasepool {
		NSError *err = nil;
		NSURL *u = [NSURL fileURLWithPath:nsstr(path)];
		if ([[NSFileManager defaultManager] trashItemAtURL:u resultingItemURL:nil error:&err]) return NULL;
		return strdup((err.localizedDescription ?: @"cannot move to the Trash").UTF8String);
	}
}

// crewOriginal returns where a bundle really is that macOS runs from a read-only copy (App Translocation), NULL if the
// system does not say (malloc'd, for Go to free). The function has no public header, so it is looked up; without it the
// app knows no more than before.
static char *crewOriginal(const char *path) {
	@autoreleasepool {
		CFURLRef (*original)(CFURLRef, CFErrorRef *) = dlsym(RTLD_DEFAULT, "SecTranslocateCreateOriginalPathForURL");
		if (!original) return NULL;
		NSURL *u = CFBridgingRelease(original((__bridge CFURLRef)[NSURL fileURLWithPath:nsstr(path)], NULL));
		return u.path ? strdup(u.path.fileSystemRepresentation) : NULL;
	}
}

// crewOnMain runs the queued Go work on the main thread (macOnMain).
static void crewOnMain(void) { dispatch_async(dispatch_get_main_queue(), ^{ goMacOnMain(); }); }

static void crewUnhotkey(int slot) {
	if (slot >= 0 && slot < 32 && crewKeys[slot]) { UnregisterEventHotKey(crewKeys[slot]); crewKeys[slot] = NULL; }
}
*/
import "C"

import (
	"errors"
	"os"
	"unsafe"
)

func macRunWindow(kind, url string, size, side int, devtools bool) {
	ck, cu, ct := C.CString(kind), C.CString(url), C.CString(toolTitle(kind, os.Getenv("POECREW_LANG")))
	defer C.free(unsafe.Pointer(ck))
	defer C.free(unsafe.Pointer(cu))
	defer C.free(unsafe.Pointer(ct))
	app := C.crewSizes{stdW: appStdW, stdH: appStdH, minW: appMinW, minH: appMinH, maxW: appMaxW, maxH: appMaxH}
	pageW, pageH := winSize(kind)
	switch kind {
	case "overlay":
		pageW = 0
	case cardKind: // a column anywhere until its first card (crewCardPlace)
		pageW = 420
	case planKind:
		var w, h C.int
		C.crewScreen(&w, &h)
		pageW = planWidth(int(w), int(h), size, 1)
	}
	C.crewRunWindow(ck, cu, C.BOOL(overlayKind(kind)), C.int(size), C.int(side), app, ct, C.int(pageW), C.int(pageH), cBool(devtools))
}

func macFront() { C.crewFront() }

// macIsWeb: may a link to u go to the system's browser? (crewWebURL, the windows ask it themselves.)
func macIsWeb(u string) bool {
	c := C.CString(u)
	defer C.free(unsafe.Pointer(c))
	return C.crewIsWeb(c) != 0
}

// macHelpers names the web view's processes of this window process (perf_darwin.go).
func macHelpers() (h [3]int) {
	var c [3]C.int
	C.crewHelpers(&c[0])
	for i := range c {
		h[i] = int(c[i])
	}
	return h
}

func macMainInit(png []byte) { C.crewMainInit(unsafe.Pointer(&png[0]), C.int(len(png))) }

func macMainRun() { C.crewMainRun() }

func macHotkey(slot, id, code, mods int) bool {
	return C.crewHotkey(C.int(slot), C.int(id), C.int(code), C.int(mods)) != 0
}

func macUnhotkey(slot int) { C.crewUnhotkey(C.int(slot)) }

func macWakeMain() { C.crewOnMain() }

// macTrash moves path to the Trash.
func macTrash(path string) error {
	cp := C.CString(path)
	defer C.free(unsafe.Pointer(cp))
	if e := C.crewTrash(cp); e != nil {
		defer C.free(unsafe.Pointer(e))
		return errors.New(C.GoString(e))
	}
	return nil
}

// macOriginal is where the bundle at path, a read-only copy, comes from; "" if the system does not say.
func macOriginal(path string) string {
	cp := C.CString(path)
	defer C.free(unsafe.Pointer(cp))
	p := C.crewOriginal(cp)
	if p == nil {
		return ""
	}
	defer C.free(unsafe.Pointer(p))
	return C.GoString(p)
}

// macPickFile must run on the main thread (macOnMain).
func macPickFile(title, startDir string) string {
	ct, cd := C.CString(title), C.CString(startDir)
	defer C.free(unsafe.Pointer(ct))
	defer C.free(unsafe.Pointer(cd))
	p := C.crewPickFile(ct, cd)
	if p == nil {
		return ""
	}
	defer C.free(unsafe.Pointer(p))
	return C.GoString(p)
}

func cBool(b bool) C.int {
	if b {
		return 1
	}
	return 0
}
