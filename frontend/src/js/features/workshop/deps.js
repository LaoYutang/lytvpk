export const workshopDeps = {
  switchAppPage: undefined,
  showNotification: undefined,
  showError: undefined,
  BrowserOpenURL: undefined,
  ClipboardGetText: undefined,
  ClipboardSetText: undefined,
  FetchWorkshopList: undefined,
  FetchWorkshopDetail: undefined,
  TranslateWorkshopDescription: undefined,
  TranslateWorkshopDescriptionBatch: undefined,
  GetWorkshopTranslateProvider: undefined,
  GetWorkshopBrowserTarget: undefined,
  IsSelectingIP: undefined,
  closeModal: undefined,
  openWorkshopModal: undefined,
  openWorkshopParse: undefined,
  EventsOn: undefined,
  GetWorkshopWatchLaterStorage: undefined,
  SaveWorkshopWatchLaterStorage: undefined,
};

export function configureWorkshopBrowser(deps) {
  Object.assign(workshopDeps, deps);
}
