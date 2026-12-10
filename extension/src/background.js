// the toolbar button opens the side panel, the panel does its own requests
chrome.sidePanel.setPanelBehavior({ openPanelOnActionClick: true }).catch((err) => console.error(err));
