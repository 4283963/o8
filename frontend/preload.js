const { contextBridge, ipcRenderer } = require('electron');

contextBridge.exposeInMainWorld('electronAPI', {
  toggleWindow: () => ipcRenderer.send('toggle-window'),
  hideWindow: () => ipcRenderer.send('hide-window'),
  quitApp: () => ipcRenderer.send('quit-app'),
  onApiBase: (callback) => {
    ipcRenderer.on('api-base', (event, base) => {
      callback(base);
    });
  }
});
