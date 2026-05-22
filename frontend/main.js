const { app, BrowserWindow, Tray, Menu, nativeImage, screen, ipcMain } = require('electron');
const path = require('path');

let mainWindow = null;
let tray = null;
let isQuitting = false;

const WINDOW_WIDTH = 320;
const WINDOW_HEIGHT = 480;
const API_BASE = 'http://localhost:9528';

function createWindow() {
  const { workArea } = screen.getPrimaryDisplay();
  const x = workArea.width - WINDOW_WIDTH - 20;
  const y = workArea.height - WINDOW_HEIGHT - 20;

  mainWindow = new BrowserWindow({
    width: WINDOW_WIDTH,
    height: WINDOW_HEIGHT,
    x,
    y,
    frame: false,
    transparent: true,
    resizable: true,
    alwaysOnTop: true,
    skipTaskbar: true,
    show: false,
    webPreferences: {
      preload: path.join(__dirname, 'preload.js'),
      contextIsolation: true,
      nodeIntegration: false
    }
  });

  mainWindow.loadFile('renderer/index.html');

  mainWindow.on('close', (e) => {
    if (!isQuitting) {
      e.preventDefault();
      mainWindow.hide();
    }
  });

  mainWindow.webContents.on('did-finish-load', () => {
    mainWindow.webContents.send('api-base', API_BASE);
  });
}

function createTray() {
  const icon = nativeImage.createEmpty();
  tray = new Tray(icon);

  const contextMenu = Menu.buildFromTemplate([
    { label: '显示窗口', click: () => showWindow() },
    { label: '隐藏窗口', click: () => hideWindow() },
    { type: 'separator' },
    { label: '退出', click: () => quitApp() }
  ]);

  tray.setToolTip('Clip-Sync');
  tray.setContextMenu(contextMenu);

  tray.on('click', () => {
    if (mainWindow.isVisible()) {
      mainWindow.hide();
    } else {
      showWindow();
    }
  });
}

function showWindow() {
  if (!mainWindow) return;
  const { workArea } = screen.getPrimaryDisplay();
  const bounds = mainWindow.getBounds();
  mainWindow.setPosition(
    workArea.width - bounds.width - 20,
    workArea.height - bounds.height - 20
  );
  mainWindow.show();
  mainWindow.focus();
}

function hideWindow() {
  if (mainWindow) {
    mainWindow.hide();
  }
}

function quitApp() {
  isQuitting = true;
  if (mainWindow) {
    mainWindow.close();
  }
  if (tray) {
    tray.destroy();
  }
  app.quit();
}

app.whenReady().then(() => {
  createWindow();
  createTray();

  setTimeout(() => {
    showWindow();
  }, 500);

  app.on('activate', () => {
    if (BrowserWindow.getAllWindows().length === 0) {
      createWindow();
    }
  });
});

app.on('window-all-closed', (e) => {
  if (process.platform !== 'darwin') {
    app.quit();
  }
});

ipcMain.on('toggle-window', () => {
  if (mainWindow.isVisible()) {
    mainWindow.hide();
  } else {
    showWindow();
  }
});

ipcMain.on('hide-window', () => {
  hideWindow();
});

ipcMain.on('quit-app', () => {
  quitApp();
});
