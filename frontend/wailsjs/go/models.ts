export namespace app {
	
	export class APILineStatus {
	    line: string;
	    ipPoolFallback: boolean;
	
	    static createFrom(source: any = {}) {
	        return new APILineStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.line = source["line"];
	        this.ipPoolFallback = source["ipPoolFallback"];
	    }
	}
	export class AddonListOrderInfo {
	    exists: boolean;
	    order: string[];
	
	    static createFrom(source: any = {}) {
	        return new AddonListOrderInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.exists = source["exists"];
	        this.order = source["order"];
	    }
	}
	export class MCPSettings {
	    enabled: boolean;
	    workshopAccess: boolean;
	    modDownloadAccess: boolean;
	    modReadAccess: boolean;
	    modWriteAccess: boolean;
	    port: number;
	
	    static createFrom(source: any = {}) {
	        return new MCPSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.workshopAccess = source["workshopAccess"];
	        this.modDownloadAccess = source["modDownloadAccess"];
	        this.modReadAccess = source["modReadAccess"];
	        this.modWriteAccess = source["modWriteAccess"];
	        this.port = source["port"];
	    }
	}
	export class WindowState {
	    width: number;
	    height: number;
	    maximised?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new WindowState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.width = source["width"];
	        this.height = source["height"];
	        this.maximised = source["maximised"];
	    }
	}
	export class SavedDirectory {
	    path: string;
	    lastUsed: string;
	
	    static createFrom(source: any = {}) {
	        return new SavedDirectory(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.lastUsed = source["lastUsed"];
	    }
	}
	export class RotationConfig {
	    enableCharacters: boolean;
	    enableWeapons: boolean;
	
	    static createFrom(source: any = {}) {
	        return new RotationConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enableCharacters = source["enableCharacters"];
	        this.enableWeapons = source["enableWeapons"];
	    }
	}
	export class WorkshopDNSConfig {
	    mode: string;
	    customAddress: string;
	
	    static createFrom(source: any = {}) {
	        return new WorkshopDNSConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.mode = source["mode"];
	        this.customAddress = source["customAddress"];
	    }
	}
	export class ConfigFile {
	    apiLine: string;
	    workshopProxy: network.WorkshopProxyConfig;
	    workshopDNS?: WorkshopDNSConfig;
	    modRotationConfig: RotationConfig;
	    workshopPreferredIP?: boolean;
	    workshopFixedIP?: string;
	    workshopIPOperator?: string;
	    maxConcurrentDownloads: number;
	    workshopMetaEnabled?: boolean;
	    workshopUpdateCheckEnabled?: boolean;
	    workshopBrowserTarget?: string;
	    workshopTranslateProvider?: string;
	    workshopTranslateCustomBaseURL?: string;
	    workshopTranslateCustomAPIKey?: string;
	    workshopTranslateCustomModelId?: string;
	    defaultDirectory: string;
	    savedDirectories: SavedDirectory[];
	    lastActiveDirectory: string;
	    displayMode: string;
	    serverDisplayMode: string;
	    sortType: string;
	    sortOrder: string;
	    filterLayoutMode: string;
	    boxSelectionEnabled?: boolean;
	    ctrlClickSelectionEnabled?: boolean;
	    theme: string;
	    ignoredVersion: string;
	    lastUpdateCheckTime: string;
	    windowState?: WindowState;
	    snapshotDirectory?: string;
	    mcpSettings?: MCPSettings;
	    mcpTokenDigest?: string;
	    migrationVersion: number;
	
	    static createFrom(source: any = {}) {
	        return new ConfigFile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.apiLine = source["apiLine"];
	        this.workshopProxy = this.convertValues(source["workshopProxy"], network.WorkshopProxyConfig);
	        this.workshopDNS = this.convertValues(source["workshopDNS"], WorkshopDNSConfig);
	        this.modRotationConfig = this.convertValues(source["modRotationConfig"], RotationConfig);
	        this.workshopPreferredIP = source["workshopPreferredIP"];
	        this.workshopFixedIP = source["workshopFixedIP"];
	        this.workshopIPOperator = source["workshopIPOperator"];
	        this.maxConcurrentDownloads = source["maxConcurrentDownloads"];
	        this.workshopMetaEnabled = source["workshopMetaEnabled"];
	        this.workshopUpdateCheckEnabled = source["workshopUpdateCheckEnabled"];
	        this.workshopBrowserTarget = source["workshopBrowserTarget"];
	        this.workshopTranslateProvider = source["workshopTranslateProvider"];
	        this.workshopTranslateCustomBaseURL = source["workshopTranslateCustomBaseURL"];
	        this.workshopTranslateCustomAPIKey = source["workshopTranslateCustomAPIKey"];
	        this.workshopTranslateCustomModelId = source["workshopTranslateCustomModelId"];
	        this.defaultDirectory = source["defaultDirectory"];
	        this.savedDirectories = this.convertValues(source["savedDirectories"], SavedDirectory);
	        this.lastActiveDirectory = source["lastActiveDirectory"];
	        this.displayMode = source["displayMode"];
	        this.serverDisplayMode = source["serverDisplayMode"];
	        this.sortType = source["sortType"];
	        this.sortOrder = source["sortOrder"];
	        this.filterLayoutMode = source["filterLayoutMode"];
	        this.boxSelectionEnabled = source["boxSelectionEnabled"];
	        this.ctrlClickSelectionEnabled = source["ctrlClickSelectionEnabled"];
	        this.theme = source["theme"];
	        this.ignoredVersion = source["ignoredVersion"];
	        this.lastUpdateCheckTime = source["lastUpdateCheckTime"];
	        this.windowState = this.convertValues(source["windowState"], WindowState);
	        this.snapshotDirectory = source["snapshotDirectory"];
	        this.mcpSettings = this.convertValues(source["mcpSettings"], MCPSettings);
	        this.mcpTokenDigest = source["mcpTokenDigest"];
	        this.migrationVersion = source["migrationVersion"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ConflictVPKFile {
	    name: string;
	    path: string;
	    title: string;
	    location: string;
	
	    static createFrom(source: any = {}) {
	        return new ConflictVPKFile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.path = source["path"];
	        this.title = source["title"];
	        this.location = source["location"];
	    }
	}
	export class ConflictGroup {
	    vpk_files: ConflictVPKFile[];
	    files: string[];
	    file_count: number;
	    files_truncated: boolean;
	    severity: string;
	
	    static createFrom(source: any = {}) {
	        return new ConflictGroup(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.vpk_files = this.convertValues(source["vpk_files"], ConflictVPKFile);
	        this.files = source["files"];
	        this.file_count = source["file_count"];
	        this.files_truncated = source["files_truncated"];
	        this.severity = source["severity"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ConflictResult {
	    total_conflicts: number;
	    conflict_groups: ConflictGroup[];
	
	    static createFrom(source: any = {}) {
	        return new ConflictResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.total_conflicts = source["total_conflicts"];
	        this.conflict_groups = this.convertValues(source["conflict_groups"], ConflictGroup);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class DownloadBatchFailure {
	    id: string;
	    error: string;
	
	    static createFrom(source: any = {}) {
	        return new DownloadBatchFailure(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.error = source["error"];
	    }
	}
	export class DownloadBatchResult {
	    applied: number;
	    skipped: number;
	    failures: DownloadBatchFailure[];
	    confirmation: string;
	    known: number;
	    unknown: number;
	
	    static createFrom(source: any = {}) {
	        return new DownloadBatchResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.applied = source["applied"];
	        this.skipped = source["skipped"];
	        this.failures = this.convertValues(source["failures"], DownloadBatchFailure);
	        this.confirmation = source["confirmation"];
	        this.known = source["known"];
	        this.unknown = source["unknown"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class DownloadExitRisk {
	    downloads: boolean;
	    downloadLossRisk: boolean;
	    downloadIdentityUnknown: boolean;
	
	    static createFrom(source: any = {}) {
	        return new DownloadExitRisk(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.downloads = source["downloads"];
	        this.downloadLossRisk = source["downloadLossRisk"];
	        this.downloadIdentityUnknown = source["downloadIdentityUnknown"];
	    }
	}
	export class ModUpdateTarget {
	    path: string;
	    workshop_id: string;
	    version: string;
	    downloaded_at: string;
	    tracking_started_at?: string;
	
	    static createFrom(source: any = {}) {
	        return new ModUpdateTarget(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.workshop_id = source["workshop_id"];
	        this.version = source["version"];
	        this.downloaded_at = source["downloaded_at"];
	        this.tracking_started_at = source["tracking_started_at"];
	    }
	}
	export class DownloadTask {
	    cover_status: string;
	    cover_downloaded_size: number;
	    cover_total_size: number;
	    cover_error: string;
	    cover_has_previous: boolean;
	    cover_available: boolean;
	    cover_revision: number;
	    cover_sequence: number;
	    id: string;
	    workshop_id: string;
	    title: string;
	    filename: string;
	    file_path: string;
	    preview_url: string;
	    file_url: string;
	    use_optimized_ip: boolean;
	    status: string;
	    progress: number;
	    total_size: number;
	    downloaded_size: number;
	    speed: string;
	    error: string;
	    notice?: string;
	    description: string;
	    created_at: string;
	    update_target?: ModUpdateTarget;
	    update_attempt?: number;
	    finished_at?: string;
	
	    static createFrom(source: any = {}) {
	        return new DownloadTask(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.cover_status = source["cover_status"];
	        this.cover_downloaded_size = source["cover_downloaded_size"];
	        this.cover_total_size = source["cover_total_size"];
	        this.cover_error = source["cover_error"];
	        this.cover_has_previous = source["cover_has_previous"];
	        this.cover_available = source["cover_available"];
	        this.cover_revision = source["cover_revision"];
	        this.cover_sequence = source["cover_sequence"];
	        this.id = source["id"];
	        this.workshop_id = source["workshop_id"];
	        this.title = source["title"];
	        this.filename = source["filename"];
	        this.file_path = source["file_path"];
	        this.preview_url = source["preview_url"];
	        this.file_url = source["file_url"];
	        this.use_optimized_ip = source["use_optimized_ip"];
	        this.status = source["status"];
	        this.progress = source["progress"];
	        this.total_size = source["total_size"];
	        this.downloaded_size = source["downloaded_size"];
	        this.speed = source["speed"];
	        this.error = source["error"];
	        this.notice = source["notice"];
	        this.description = source["description"];
	        this.created_at = source["created_at"];
	        this.update_target = this.convertValues(source["update_target"], ModUpdateTarget);
	        this.update_attempt = source["update_attempt"];
	        this.finished_at = source["finished_at"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class DroppedFolderInfo {
	    path: string;
	    vpkPaths: string[];
	    hasResources: boolean;
	    error: string;
	
	    static createFrom(source: any = {}) {
	        return new DroppedFolderInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.vpkPaths = source["vpkPaths"];
	        this.hasResources = source["hasResources"];
	        this.error = source["error"];
	    }
	}
	export class DropFolderInspection {
	    addonsDir: string;
	    folders: DroppedFolderInfo[];
	
	    static createFrom(source: any = {}) {
	        return new DropFolderInspection(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.addonsDir = source["addonsDir"];
	        this.folders = this.convertValues(source["folders"], DroppedFolderInfo);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class DropImportItemResult {
	    path: string;
	    name: string;
	    kind: string;
	    success: boolean;
	    skipped: boolean;
	    message: string;
	    outputPath: string;
	
	    static createFrom(source: any = {}) {
	        return new DropImportItemResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.name = source["name"];
	        this.kind = source["kind"];
	        this.success = source["success"];
	        this.skipped = source["skipped"];
	        this.message = source["message"];
	        this.outputPath = source["outputPath"];
	    }
	}
	export class DropImportRequest {
	    path: string;
	    folderAction: string;
	    vpkPaths: string[];
	
	    static createFrom(source: any = {}) {
	        return new DropImportRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.folderAction = source["folderAction"];
	        this.vpkPaths = source["vpkPaths"];
	    }
	}
	export class DropImportResult {
	    total: number;
	    succeeded: number;
	    failed: number;
	    skipped: number;
	    items: DropImportItemResult[];
	    hasInstallChanges: boolean;
	
	    static createFrom(source: any = {}) {
	        return new DropImportResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.total = source["total"];
	        this.succeeded = source["succeeded"];
	        this.failed = source["failed"];
	        this.skipped = source["skipped"];
	        this.items = this.convertValues(source["items"], DropImportItemResult);
	        this.hasInstallChanges = source["hasInstallChanges"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class RecentServer {
	    name: string;
	    address: string;
	    lastConnectedAt: number;
	
	    static createFrom(source: any = {}) {
	        return new RecentServer(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.address = source["address"];
	        this.lastConnectedAt = source["lastConnectedAt"];
	    }
	}
	export class SavedServer {
	    id?: string;
	    name: string;
	    address: string;
	    weight: number;
	    panelUrl?: string;
	    panelPassword?: string;
	    panelPasswordEncrypted?: string;
	    panelPasswordSet?: boolean;
	    clearPanelPassword?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new SavedServer(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.address = source["address"];
	        this.weight = source["weight"];
	        this.panelUrl = source["panelUrl"];
	        this.panelPassword = source["panelPassword"];
	        this.panelPasswordEncrypted = source["panelPasswordEncrypted"];
	        this.panelPasswordSet = source["panelPasswordSet"];
	        this.clearPanelPassword = source["clearPanelPassword"];
	    }
	}
	export class ServerStorage {
	    servers: SavedServer[];
	    recentServers: RecentServer[];
	
	    static createFrom(source: any = {}) {
	        return new ServerStorage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.servers = this.convertValues(source["servers"], SavedServer);
	        this.recentServers = this.convertValues(source["recentServers"], RecentServer);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class FavoriteServerBatchResult {
	    added: number;
	    storage: ServerStorage;
	
	    static createFrom(source: any = {}) {
	        return new FavoriteServerBatchResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.added = source["added"];
	        this.storage = this.convertValues(source["storage"], ServerStorage);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class FavoriteServerInput {
	    line: number;
	    name: string;
	    address: string;
	
	    static createFrom(source: any = {}) {
	        return new FavoriteServerInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.line = source["line"];
	        this.name = source["name"];
	        this.address = source["address"];
	    }
	}
	export class LocalStorageMigrationPayload {
	    config: string;
	    theme: string;
	    lastUpdateCheckTime: string;
	    servers: string;
	    recentServers: string;
	    watchLaterItems: string;
	
	    static createFrom(source: any = {}) {
	        return new LocalStorageMigrationPayload(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.config = source["config"];
	        this.theme = source["theme"];
	        this.lastUpdateCheckTime = source["lastUpdateCheckTime"];
	        this.servers = source["servers"];
	        this.recentServers = source["recentServers"];
	        this.watchLaterItems = source["watchLaterItems"];
	    }
	}
	
	export class MCPStatus {
	    settings: MCPSettings;
	    running: boolean;
	    url: string;
	    hasToken: boolean;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new MCPStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.settings = this.convertValues(source["settings"], MCPSettings);
	        this.running = source["running"];
	        this.url = source["url"];
	        this.hasToken = source["hasToken"];
	        this.error = source["error"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class MirrorWithLatency {
	    url: string;
	    latency: number;
	
	    static createFrom(source: any = {}) {
	        return new MirrorWithLatency(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.url = source["url"];
	        this.latency = source["latency"];
	    }
	}
	export class ModCategory {
	    id: string;
	    name: string;
	
	    static createFrom(source: any = {}) {
	        return new ModCategory(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	    }
	}
	export class ModPart {
	    file: string;
	    kind: string;
	    use: boolean;
	    group?: string;
	
	    static createFrom(source: any = {}) {
	        return new ModPart(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.file = source["file"];
	        this.kind = source["kind"];
	        this.use = source["use"];
	        this.group = source["group"];
	    }
	}
	export class ModPack {
	    id: string;
	    name: string;
	    parts: ModPart[];
	    type: string;
	
	    static createFrom(source: any = {}) {
	        return new ModPack(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.parts = this.convertValues(source["parts"], ModPart);
	        this.type = source["type"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ModLibrary {
	    root: string;
	    revision: number;
	    categories: ModCategory[];
	    packTypes: ModCategory[];
	    classes: Record<string, string>;
	    roles: Record<string, string>;
	    packs: ModPack[];
	    auto: string[];
	    mode: string;
	    active: string;
	    previous: string[];
	    backups: Record<string, any>;
	    picks: Record<string, string>;
	
	    static createFrom(source: any = {}) {
	        return new ModLibrary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.root = source["root"];
	        this.revision = source["revision"];
	        this.categories = this.convertValues(source["categories"], ModCategory);
	        this.packTypes = this.convertValues(source["packTypes"], ModCategory);
	        this.classes = source["classes"];
	        this.roles = source["roles"];
	        this.packs = this.convertValues(source["packs"], ModPack);
	        this.auto = source["auto"];
	        this.mode = source["mode"];
	        this.active = source["active"];
	        this.previous = source["previous"];
	        this.backups = source["backups"];
	        this.picks = source["picks"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	export class ModUpdateItem {
	    path: string;
	    workshop_id: string;
	    version: string;
	    downloaded_at: string;
	    tracking_started_at?: string;
	    title: string;
	    filename: string;
	    location: string;
	    ignored: boolean;
	    blocked_reason?: string;
	
	    static createFrom(source: any = {}) {
	        return new ModUpdateItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.workshop_id = source["workshop_id"];
	        this.version = source["version"];
	        this.downloaded_at = source["downloaded_at"];
	        this.tracking_started_at = source["tracking_started_at"];
	        this.title = source["title"];
	        this.filename = source["filename"];
	        this.location = source["location"];
	        this.ignored = source["ignored"];
	        this.blocked_reason = source["blocked_reason"];
	    }
	}
	export class ModUpdateRecord {
	    path: string;
	    workshop_id: string;
	    version: string;
	    downloaded_at: string;
	    tracking_started_at?: string;
	    root: string;
	    title: string;
	    filename: string;
	    location: string;
	    task_id: string;
	    attempt: number;
	    status: string;
	    error: string;
	    finished_at: string;
	
	    static createFrom(source: any = {}) {
	        return new ModUpdateRecord(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.workshop_id = source["workshop_id"];
	        this.version = source["version"];
	        this.downloaded_at = source["downloaded_at"];
	        this.tracking_started_at = source["tracking_started_at"];
	        this.root = source["root"];
	        this.title = source["title"];
	        this.filename = source["filename"];
	        this.location = source["location"];
	        this.task_id = source["task_id"];
	        this.attempt = source["attempt"];
	        this.status = source["status"];
	        this.error = source["error"];
	        this.finished_at = source["finished_at"];
	    }
	}
	export class ModUpdateSnapshot {
	    root: string;
	    items: ModUpdateItem[];
	    history: ModUpdateRecord[];
	
	    static createFrom(source: any = {}) {
	        return new ModUpdateSnapshot(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.root = source["root"];
	        this.items = this.convertValues(source["items"], ModUpdateItem);
	        this.history = this.convertValues(source["history"], ModUpdateRecord);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ModUpdateSubmission {
	    path: string;
	    task_id: string;
	    error: string;
	
	    static createFrom(source: any = {}) {
	        return new ModUpdateSubmission(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.task_id = source["task_id"];
	        this.error = source["error"];
	    }
	}
	
	export class ProgressInfo {
	    current: number;
	    total: number;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new ProgressInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.current = source["current"];
	        this.total = source["total"];
	        this.message = source["message"];
	    }
	}
	export class ModelStatsScanState {
	    status: string;
	    running: boolean;
	    scanId?: string;
	    rootDir?: string;
	    progress: ProgressInfo;
	
	    static createFrom(source: any = {}) {
	        return new ModelStatsScanState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.status = source["status"];
	        this.running = source["running"];
	        this.scanId = source["scanId"];
	        this.rootDir = source["rootDir"];
	        this.progress = this.convertValues(source["progress"], ProgressInfo);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class MoveResult {
	    successCount: number;
	    failCount: number;
	    errors: string[];
	
	    static createFrom(source: any = {}) {
	        return new MoveResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.successCount = source["successCount"];
	        this.failCount = source["failCount"];
	        this.errors = source["errors"];
	    }
	}
	export class PanelChapter {
	    code: string;
	    title: string;
	    modes: string[];
	
	    static createFrom(source: any = {}) {
	        return new PanelChapter(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.title = source["title"];
	        this.modes = source["modes"];
	    }
	}
	export class PanelCampaign {
	    title: string;
	    chapters: PanelChapter[];
	    vpkName: string;
	
	    static createFrom(source: any = {}) {
	        return new PanelCampaign(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.title = source["title"];
	        this.chapters = this.convertValues(source["chapters"], PanelChapter);
	        this.vpkName = source["vpkName"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class PanelMapFile {
	    name: string;
	    size: string;
	
	    static createFrom(source: any = {}) {
	        return new PanelMapFile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.size = source["size"];
	    }
	}
	export class PanelMapHotReloadResult {
	    status: string;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new PanelMapHotReloadResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.status = source["status"];
	        this.message = source["message"];
	    }
	}
	export class PanelMapHotReloadStatus {
	    using_default: boolean;
	
	    static createFrom(source: any = {}) {
	        return new PanelMapHotReloadStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.using_default = source["using_default"];
	    }
	}
	export class PanelMapIssue {
	    dictionaryMissing: number;
	    dictionaryUnreadable: boolean;
	    globalScripts: number;
	    scriptOverrides: number;
	
	    static createFrom(source: any = {}) {
	        return new PanelMapIssue(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.dictionaryMissing = source["dictionaryMissing"];
	        this.dictionaryUnreadable = source["dictionaryUnreadable"];
	        this.globalScripts = source["globalScripts"];
	        this.scriptOverrides = source["scriptOverrides"];
	    }
	}
	export class PanelMapIssuesResponse {
	    supported: boolean;
	    items: Record<string, PanelMapIssue>;
	
	    static createFrom(source: any = {}) {
	        return new PanelMapIssuesResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.supported = source["supported"];
	        this.items = this.convertValues(source["items"], PanelMapIssue, true);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class PanelMapUploadTask {
	    id: string;
	    server_id: string;
	    server_name: string;
	    file_path: string;
	    filename: string;
	    upload_id: string;
	    status: string;
	    progress: number;
	    total_chunks: number;
	    uploaded_chunks: number[];
	    total_size: number;
	    uploaded_size: number;
	    speed: string;
	    error: string;
	    created_at: string;
	
	    static createFrom(source: any = {}) {
	        return new PanelMapUploadTask(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.server_id = source["server_id"];
	        this.server_name = source["server_name"];
	        this.file_path = source["file_path"];
	        this.filename = source["filename"];
	        this.upload_id = source["upload_id"];
	        this.status = source["status"];
	        this.progress = source["progress"];
	        this.total_chunks = source["total_chunks"];
	        this.uploaded_chunks = source["uploaded_chunks"];
	        this.total_size = source["total_size"];
	        this.uploaded_size = source["uploaded_size"];
	        this.speed = source["speed"];
	        this.error = source["error"];
	        this.created_at = source["created_at"];
	    }
	}
	export class PanelUser {
	    name: string;
	    id: number;
	    steamid: string;
	    ip: string;
	    location: string;
	    status: string;
	    delay: number;
	    loss: number;
	    duration: string;
	    linkrate: number;
	
	    static createFrom(source: any = {}) {
	        return new PanelUser(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.id = source["id"];
	        this.steamid = source["steamid"];
	        this.ip = source["ip"];
	        this.location = source["location"];
	        this.status = source["status"];
	        this.delay = source["delay"];
	        this.loss = source["loss"];
	        this.duration = source["duration"];
	        this.linkrate = source["linkrate"];
	    }
	}
	export class PanelServerStatus {
	    users: PanelUser[];
	    players: string;
	    map: string;
	    hostname: string;
	    name: string;
	    serverName: string;
	    difficulty: string;
	    gameMode: string;
	
	    static createFrom(source: any = {}) {
	        return new PanelServerStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.users = this.convertValues(source["users"], PanelUser);
	        this.players = source["players"];
	        this.map = source["map"];
	        this.hostname = source["hostname"];
	        this.name = source["name"];
	        this.serverName = source["serverName"];
	        this.difficulty = source["difficulty"];
	        this.gameMode = source["gameMode"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class PlayerInfo {
	    name: string;
	    score: number;
	    duration: number;
	
	    static createFrom(source: any = {}) {
	        return new PlayerInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.score = source["score"];
	        this.duration = source["duration"];
	    }
	}
	export class ProblemModScanItem {
	    name: string;
	    path: string;
	    size: number;
	    lastModified: string;
	    title: string;
	    primaryTag: string;
	    secondaryTags: string[];
	    workshopId: string;
	
	    static createFrom(source: any = {}) {
	        return new ProblemModScanItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.path = source["path"];
	        this.size = source["size"];
	        this.lastModified = source["lastModified"];
	        this.title = source["title"];
	        this.primaryTag = source["primaryTag"];
	        this.secondaryTags = source["secondaryTags"];
	        this.workshopId = source["workshopId"];
	    }
	}
	export class ProblemModScanSession {
	    active: boolean;
	    status: string;
	    rootDir: string;
	    round: number;
	    originalEnabled: ProblemModScanItem[];
	    fixedMods?: ProblemModScanItem[];
	    phase?: string;
	    finding?: string;
	    currentCandidates: ProblemModScanItem[];
	    currentDisabled: ProblemModScanItem[];
	    currentEnabled: ProblemModScanItem[];
	    appliedDisabled: ProblemModScanItem[];
	    suspiciousMod?: ProblemModScanItem;
	    startedAt: string;
	    updatedAt: string;
	    message?: string;
	
	    static createFrom(source: any = {}) {
	        return new ProblemModScanSession(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.active = source["active"];
	        this.status = source["status"];
	        this.rootDir = source["rootDir"];
	        this.round = source["round"];
	        this.originalEnabled = this.convertValues(source["originalEnabled"], ProblemModScanItem);
	        this.fixedMods = this.convertValues(source["fixedMods"], ProblemModScanItem);
	        this.phase = source["phase"];
	        this.finding = source["finding"];
	        this.currentCandidates = this.convertValues(source["currentCandidates"], ProblemModScanItem);
	        this.currentDisabled = this.convertValues(source["currentDisabled"], ProblemModScanItem);
	        this.currentEnabled = this.convertValues(source["currentEnabled"], ProblemModScanItem);
	        this.appliedDisabled = this.convertValues(source["appliedDisabled"], ProblemModScanItem);
	        this.suspiciousMod = this.convertValues(source["suspiciousMod"], ProblemModScanItem);
	        this.startedAt = source["startedAt"];
	        this.updatedAt = source["updatedAt"];
	        this.message = source["message"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	
	
	
	export class ServerInfo {
	    name: string;
	    map: string;
	    players: number;
	    max_players: number;
	    gamedir: string;
	    mode: string;
	
	    static createFrom(source: any = {}) {
	        return new ServerInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.map = source["map"];
	        this.players = source["players"];
	        this.max_players = source["max_players"];
	        this.gamedir = source["gamedir"];
	        this.mode = source["mode"];
	    }
	}
	
	export class SnapshotRestoreFile {
	    kind: string;
	    fileName: string;
	    detail: string;
	    size?: number;
	    destructive?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new SnapshotRestoreFile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.fileName = source["fileName"];
	        this.detail = source["detail"];
	        this.size = source["size"];
	        this.destructive = source["destructive"];
	    }
	}
	export class SnapshotRestoreAction {
	    kind: string;
	    kinds: string[];
	    modName: string;
	    fileName: string;
	    detail: string;
	    size?: number;
	    destructive?: boolean;
	    files: SnapshotRestoreFile[];
	
	    static createFrom(source: any = {}) {
	        return new SnapshotRestoreAction(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.kinds = source["kinds"];
	        this.modName = source["modName"];
	        this.fileName = source["fileName"];
	        this.detail = source["detail"];
	        this.size = source["size"];
	        this.destructive = source["destructive"];
	        this.files = this.convertValues(source["files"], SnapshotRestoreFile);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class SnapshotRestoreSummary {
	    enableCount: number;
	    disableCount: number;
	    overwriteCount: number;
	    addCount: number;
	    skipCount: number;
	    missingCount: number;
	    sidecarCount: number;
	    addonListChange: boolean;
	
	    static createFrom(source: any = {}) {
	        return new SnapshotRestoreSummary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enableCount = source["enableCount"];
	        this.disableCount = source["disableCount"];
	        this.overwriteCount = source["overwriteCount"];
	        this.addCount = source["addCount"];
	        this.skipCount = source["skipCount"];
	        this.missingCount = source["missingCount"];
	        this.sidecarCount = source["sidecarCount"];
	        this.addonListChange = source["addonListChange"];
	    }
	}
	export class SnapshotRestorePlan {
	    id: string;
	    snapshotId: string;
	    snapshotName: string;
	    snapshotType: string;
	    sourceRoot: string;
	    targetRoot: string;
	    generatedAt: string;
	    canExecute: boolean;
	    blockers: string[];
	    warnings: string[];
	    summary: SnapshotRestoreSummary;
	    actions: SnapshotRestoreAction[];
	
	    static createFrom(source: any = {}) {
	        return new SnapshotRestorePlan(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.snapshotId = source["snapshotId"];
	        this.snapshotName = source["snapshotName"];
	        this.snapshotType = source["snapshotType"];
	        this.sourceRoot = source["sourceRoot"];
	        this.targetRoot = source["targetRoot"];
	        this.generatedAt = source["generatedAt"];
	        this.canExecute = source["canExecute"];
	        this.blockers = source["blockers"];
	        this.warnings = source["warnings"];
	        this.summary = this.convertValues(source["summary"], SnapshotRestoreSummary);
	        this.actions = this.convertValues(source["actions"], SnapshotRestoreAction);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SnapshotRestoreResult {
	    planId: string;
	    message: string;
	    warnings: string[];
	
	    static createFrom(source: any = {}) {
	        return new SnapshotRestoreResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.planId = source["planId"];
	        this.message = source["message"];
	        this.warnings = source["warnings"];
	    }
	}
	
	export class SnapshotSummary {
	    id: string;
	    name: string;
	    type: string;
	    createdAt: string;
	    sourceRoot: string;
	    itemCount: number;
	    totalBytes: number;
	    directory: string;
	    hasAddonList: boolean;
	    corrupt: boolean;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new SnapshotSummary(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.type = source["type"];
	        this.createdAt = source["createdAt"];
	        this.sourceRoot = source["sourceRoot"];
	        this.itemCount = source["itemCount"];
	        this.totalBytes = source["totalBytes"];
	        this.directory = source["directory"];
	        this.hasAddonList = source["hasAddonList"];
	        this.corrupt = source["corrupt"];
	        this.error = source["error"];
	    }
	}
	export class SprayFilePayload {
	    name: string;
	    vtfBase64: string;
	    vmtText: string;
	
	    static createFrom(source: any = {}) {
	        return new SprayFilePayload(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.vtfBase64 = source["vtfBase64"];
	        this.vmtText = source["vmtText"];
	    }
	}
	export class SprayExportRequest {
	    files: SprayFilePayload[];
	
	    static createFrom(source: any = {}) {
	        return new SprayExportRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.files = this.convertValues(source["files"], SprayFilePayload);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SprayOutputFile {
	    name: string;
	    vtfPath: string;
	    vmtPath: string;
	
	    static createFrom(source: any = {}) {
	        return new SprayOutputFile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.vtfPath = source["vtfPath"];
	        this.vmtPath = source["vmtPath"];
	    }
	}
	export class SprayExportResult {
	    outputDir: string;
	    files: SprayOutputFile[];
	
	    static createFrom(source: any = {}) {
	        return new SprayExportResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.outputDir = source["outputDir"];
	        this.files = this.convertValues(source["files"], SprayOutputFile);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class SprayImportFilePayload {
	    name: string;
	    type: string;
	    base64: string;
	
	    static createFrom(source: any = {}) {
	        return new SprayImportFilePayload(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.type = source["type"];
	        this.base64 = source["base64"];
	    }
	}
	export class SprayInstallRequest {
	    packageName: string;
	    files: SprayFilePayload[];
	
	    static createFrom(source: any = {}) {
	        return new SprayInstallRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.packageName = source["packageName"];
	        this.files = this.convertValues(source["files"], SprayFilePayload);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SprayInstallResult {
	    packageName: string;
	    outputPath: string;
	    files: SprayOutputFile[];
	    totalFiles: number;
	    packedFiles: number;
	
	    static createFrom(source: any = {}) {
	        return new SprayInstallResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.packageName = source["packageName"];
	        this.outputPath = source["outputPath"];
	        this.files = this.convertValues(source["files"], SprayOutputFile);
	        this.totalFiles = source["totalFiles"];
	        this.packedFiles = source["packedFiles"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class SpraySaveVMTRequest {
	    name: string;
	
	    static createFrom(source: any = {}) {
	        return new SpraySaveVMTRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	    }
	}
	export class SpraySaveVTFRequest {
	    name: string;
	    vtfBase64: string;
	
	    static createFrom(source: any = {}) {
	        return new SpraySaveVTFRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.vtfBase64 = source["vtfBase64"];
	    }
	}
	export class SteamPlayerWeaponStats {
	    shots?: number;
	    hits?: number;
	    kills?: number;
	    headshots?: number;
	    damage?: number;
	    accuracy_percent?: number;
	    headshot_rate_percent?: number;
	
	    static createFrom(source: any = {}) {
	        return new SteamPlayerWeaponStats(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.shots = source["shots"];
	        this.hits = source["hits"];
	        this.kills = source["kills"];
	        this.headshots = source["headshots"];
	        this.damage = source["damage"];
	        this.accuracy_percent = source["accuracy_percent"];
	        this.headshot_rate_percent = source["headshot_rate_percent"];
	    }
	}
	export class SteamPlayerGameStats {
	    playtime_seconds?: number;
	    overview?: Record<string, number>;
	    weapons?: Record<string, SteamPlayerWeaponStats>;
	
	    static createFrom(source: any = {}) {
	        return new SteamPlayerGameStats(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.playtime_seconds = source["playtime_seconds"];
	        this.overview = source["overview"];
	        this.weapons = this.convertValues(source["weapons"], SteamPlayerWeaponStats, true);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SteamPlayerProfile {
	    steamid64: string;
	    nickname?: string;
	    avatar_url?: string;
	
	    static createFrom(source: any = {}) {
	        return new SteamPlayerProfile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.steamid64 = source["steamid64"];
	        this.nickname = source["nickname"];
	        this.avatar_url = source["avatar_url"];
	    }
	}
	export class SteamPlayerLookupResult {
	    status: string;
	    message?: string;
	    retry_after_seconds?: number;
	    player?: SteamPlayerProfile;
	    game?: SteamPlayerGameStats;
	
	    static createFrom(source: any = {}) {
	        return new SteamPlayerLookupResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.status = source["status"];
	        this.message = source["message"];
	        this.retry_after_seconds = source["retry_after_seconds"];
	        this.player = this.convertValues(source["player"], SteamPlayerProfile);
	        this.game = this.convertValues(source["game"], SteamPlayerGameStats);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	export class UpdateCheckResult {
	    root: string;
	    eligible_count: number;
	    total_updates: number;
	    new_detected: number;
	    unavailable_count: number;
	    failed_count: number;
	    first_error: string;
	    line: string;
	
	    static createFrom(source: any = {}) {
	        return new UpdateCheckResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.root = source["root"];
	        this.eligible_count = source["eligible_count"];
	        this.total_updates = source["total_updates"];
	        this.new_detected = source["new_detected"];
	        this.unavailable_count = source["unavailable_count"];
	        this.failed_count = source["failed_count"];
	        this.first_error = source["first_error"];
	        this.line = source["line"];
	    }
	}
	export class UpdateInfo {
	    has_update: boolean;
	    latest_ver: string;
	    current_ver: string;
	    release_note: string;
	    download_url: string;
	    metadata_source: string;
	    has_official_digest: boolean;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new UpdateInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.has_update = source["has_update"];
	        this.latest_ver = source["latest_ver"];
	        this.current_ver = source["current_ver"];
	        this.release_note = source["release_note"];
	        this.download_url = source["download_url"];
	        this.metadata_source = source["metadata_source"];
	        this.has_official_digest = source["has_official_digest"];
	        this.error = source["error"];
	    }
	}
	export class VPKEditCandidate {
	    id: string;
	    role: string;
	
	    static createFrom(source: any = {}) {
	        return new VPKEditCandidate(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.role = source["role"];
	    }
	}
	export class VPKEditDraft {
	    sessionId: string;
	    hasMeta: boolean;
	    workshopId: string;
	    idSource: string;
	    title: string;
	    description: string;
	    imageName: string;
	    trackingStartedAt: string;
	
	    static createFrom(source: any = {}) {
	        return new VPKEditDraft(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.hasMeta = source["hasMeta"];
	        this.workshopId = source["workshopId"];
	        this.idSource = source["idSource"];
	        this.title = source["title"];
	        this.description = source["description"];
	        this.imageName = source["imageName"];
	        this.trackingStartedAt = source["trackingStartedAt"];
	    }
	}
	export class VPKEditImage {
	    id: string;
	    preview: string;
	    width: number;
	    height: number;
	    name: string;
	    staticGIF: boolean;
	
	    static createFrom(source: any = {}) {
	        return new VPKEditImage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.preview = source["preview"];
	        this.width = source["width"];
	        this.height = source["height"];
	        this.name = source["name"];
	        this.staticGIF = source["staticGIF"];
	    }
	}
	export class VPKEditWorkshop {
	    workshopId: string;
	    title: string;
	    description: string;
	    images: VPKEditCandidate[];
	    warning: string;
	
	    static createFrom(source: any = {}) {
	        return new VPKEditWorkshop(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.workshopId = source["workshopId"];
	        this.title = source["title"];
	        this.description = source["description"];
	        this.images = this.convertValues(source["images"], VPKEditCandidate);
	        this.warning = source["warning"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class VPKPackResult {
	    sourceDir: string;
	    outputPath: string;
	    totalFiles: number;
	    packedFiles: number;
	    outputIsAddons: boolean;
	
	    static createFrom(source: any = {}) {
	        return new VPKPackResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sourceDir = source["sourceDir"];
	        this.outputPath = source["outputPath"];
	        this.totalFiles = source["totalFiles"];
	        this.packedFiles = source["packedFiles"];
	        this.outputIsAddons = source["outputIsAddons"];
	    }
	}
	export class VPKUnpackResult {
	    sourcePath: string;
	    outputDir: string;
	    totalFiles: number;
	    extractedFiles: number;
	
	    static createFrom(source: any = {}) {
	        return new VPKUnpackResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sourcePath = source["sourcePath"];
	        this.outputDir = source["outputDir"];
	        this.totalFiles = source["totalFiles"];
	        this.extractedFiles = source["extractedFiles"];
	    }
	}
	
	export class WorkshopChild {
	    publishedfileid: string;
	    sortorder: number;
	    file_type: number;
	
	    static createFrom(source: any = {}) {
	        return new WorkshopChild(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.publishedfileid = source["publishedfileid"];
	        this.sortorder = source["sortorder"];
	        this.file_type = source["file_type"];
	    }
	}
	
	export class  {
	    preview_url: string;
	    preview_type: number;
	
	    static createFrom(source: any = {}) {
	        return new (source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.preview_url = source["preview_url"];
	        this.preview_type = source["preview_type"];
	    }
	}
	export class WorkshopFileDetails {
	    result: number;
	    publishedfileid: string;
	    file_type: number;
	    creator: string;
	    filename: string;
	    file_size: string;
	    file_url: string;
	    preview_url: string;
	    previews: [];
	    title: string;
	    file_description: string;
	    children: WorkshopChild[];
	
	    static createFrom(source: any = {}) {
	        return new WorkshopFileDetails(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.result = source["result"];
	        this.publishedfileid = source["publishedfileid"];
	        this.file_type = source["file_type"];
	        this.creator = source["creator"];
	        this.filename = source["filename"];
	        this.file_size = source["file_size"];
	        this.file_url = source["file_url"];
	        this.preview_url = source["preview_url"];
	        this.previews = this.convertValues(source["previews"], );
	        this.title = source["title"];
	        this.file_description = source["file_description"];
	        this.children = this.convertValues(source["children"], WorkshopChild);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class WorkshopDetailsGroup {
	    root_id: string;
	    main: WorkshopFileDetails;
	    items: WorkshopFileDetails[];
	    downloadable_items: WorkshopFileDetails[];
	
	    static createFrom(source: any = {}) {
	        return new WorkshopDetailsGroup(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.root_id = source["root_id"];
	        this.main = this.convertValues(source["main"], WorkshopFileDetails);
	        this.items = this.convertValues(source["items"], WorkshopFileDetails);
	        this.downloadable_items = this.convertValues(source["downloadable_items"], WorkshopFileDetails);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class WorkshopDetailsResult {
	    groups: WorkshopDetailsGroup[];
	
	    static createFrom(source: any = {}) {
	        return new WorkshopDetailsResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.groups = this.convertValues(source["groups"], WorkshopDetailsGroup);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class WorkshopHistoryItem {
	    rootId: string;
	    title: string;
	    fileType: number;
	    parsedAt: number;
	    group: WorkshopDetailsGroup;
	
	    static createFrom(source: any = {}) {
	        return new WorkshopHistoryItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.rootId = source["rootId"];
	        this.title = source["title"];
	        this.fileType = source["fileType"];
	        this.parsedAt = source["parsedAt"];
	        this.group = this.convertValues(source["group"], WorkshopDetailsGroup);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class WorkshopHistoryStorage {
	    items: WorkshopHistoryItem[];
	
	    static createFrom(source: any = {}) {
	        return new WorkshopHistoryStorage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.items = this.convertValues(source["items"], WorkshopHistoryItem);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class WorkshopIPSettings {
	    enabled: boolean;
	    fixedIP: string;
	    operator: string;
	
	    static createFrom(source: any = {}) {
	        return new WorkshopIPSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.fixedIP = source["fixedIP"];
	        this.operator = source["operator"];
	    }
	}
	export class WorkshopPreviewItem {
	    publishedfileid: string;
	    title: string;
	    preview_url: string;
	    thumbnail_url?: string;
	    thumbnail_limited?: boolean;
	    creator: string;
	    file_type: number;
	    views: number;
	    subscriptions: number;
	    favorited: number;
	    tags: [];
	
	    static createFrom(source: any = {}) {
	        return new WorkshopPreviewItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.publishedfileid = source["publishedfileid"];
	        this.title = source["title"];
	        this.preview_url = source["preview_url"];
	        this.thumbnail_url = source["thumbnail_url"];
	        this.thumbnail_limited = source["thumbnail_limited"];
	        this.creator = source["creator"];
	        this.file_type = source["file_type"];
	        this.views = source["views"];
	        this.subscriptions = source["subscriptions"];
	        this.favorited = source["favorited"];
	        this.tags = this.convertValues(source["tags"], );
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class  {
	    tag: string;
	
	    static createFrom(source: any = {}) {
	        return new (source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.tag = source["tag"];
	    }
	}
	export class WorkshopPreviewImage {
	    preview_url: string;
	    preview_type: number;
	
	    static createFrom(source: any = {}) {
	        return new WorkshopPreviewImage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.preview_url = source["preview_url"];
	        this.preview_type = source["preview_type"];
	    }
	}
	export class WorkshopItemDetail {
	    publishedfileid: string;
	    title: string;
	    creator: string;
	    description: string;
	    file_url: string;
	    preview_url: string;
	    previews: WorkshopPreviewImage[];
	    file_type: number;
	    file_size: any;
	    time_created: any;
	    time_updated: any;
	    subscriptions: any;
	    favorited: any;
	    views: any;
	    tags: [];
	    child_items: WorkshopPreviewItem[];
	    required_items: WorkshopPreviewItem[];
	
	    static createFrom(source: any = {}) {
	        return new WorkshopItemDetail(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.publishedfileid = source["publishedfileid"];
	        this.title = source["title"];
	        this.creator = source["creator"];
	        this.description = source["description"];
	        this.file_url = source["file_url"];
	        this.preview_url = source["preview_url"];
	        this.previews = this.convertValues(source["previews"], WorkshopPreviewImage);
	        this.file_type = source["file_type"];
	        this.file_size = source["file_size"];
	        this.time_created = source["time_created"];
	        this.time_updated = source["time_updated"];
	        this.subscriptions = source["subscriptions"];
	        this.favorited = source["favorited"];
	        this.views = source["views"];
	        this.tags = this.convertValues(source["tags"], );
	        this.child_items = this.convertValues(source["child_items"], WorkshopPreviewItem);
	        this.required_items = this.convertValues(source["required_items"], WorkshopPreviewItem);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class WorkshopListResult {
	    items: WorkshopPreviewItem[];
	    total: number;
	
	    static createFrom(source: any = {}) {
	        return new WorkshopListResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.items = this.convertValues(source["items"], WorkshopPreviewItem);
	        this.total = source["total"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	export class WorkshopQueryOptions {
	    page: number;
	    search_text: string;
	    sort: string;
	    tags: string[];
	    filetype: string;
	
	    static createFrom(source: any = {}) {
	        return new WorkshopQueryOptions(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.page = source["page"];
	        this.search_text = source["search_text"];
	        this.sort = source["sort"];
	        this.tags = source["tags"];
	        this.filetype = source["filetype"];
	    }
	}
	export class WorkshopTransferItemResult {
	    sourcePath: string;
	    targetPath: string;
	    name: string;
	    status: string;
	    metaSaved: boolean;
	    warnings: string[];
	    error: string;
	
	    static createFrom(source: any = {}) {
	        return new WorkshopTransferItemResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sourcePath = source["sourcePath"];
	        this.targetPath = source["targetPath"];
	        this.name = source["name"];
	        this.status = source["status"];
	        this.metaSaved = source["metaSaved"];
	        this.warnings = source["warnings"];
	        this.error = source["error"];
	    }
	}
	export class WorkshopTransferResult {
	    total: number;
	    eligibleCount: number;
	    successCount: number;
	    failCount: number;
	    skippedCount: number;
	    warningCount: number;
	    items: WorkshopTransferItemResult[];
	
	    static createFrom(source: any = {}) {
	        return new WorkshopTransferResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.total = source["total"];
	        this.eligibleCount = source["eligibleCount"];
	        this.successCount = source["successCount"];
	        this.failCount = source["failCount"];
	        this.skippedCount = source["skippedCount"];
	        this.warningCount = source["warningCount"];
	        this.items = this.convertValues(source["items"], WorkshopTransferItemResult);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class WorkshopTranslationResult {
	    provider: string;
	    text: string;
	
	    static createFrom(source: any = {}) {
	        return new WorkshopTranslationResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.provider = source["provider"];
	        this.text = source["text"];
	    }
	}
	export class WorkshopWatchLaterItem {
	    publishedfileid: string;
	    title: string;
	    preview_url: string;
	    views: number;
	    subscriptions: number;
	    favorited: number;
	    file_type: number;
	    addedAt: string;
	
	    static createFrom(source: any = {}) {
	        return new WorkshopWatchLaterItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.publishedfileid = source["publishedfileid"];
	        this.title = source["title"];
	        this.preview_url = source["preview_url"];
	        this.views = source["views"];
	        this.subscriptions = source["subscriptions"];
	        this.favorited = source["favorited"];
	        this.file_type = source["file_type"];
	        this.addedAt = source["addedAt"];
	    }
	}
	export class WorkshopWatchLaterStorage {
	    items: WorkshopWatchLaterItem[];
	
	    static createFrom(source: any = {}) {
	        return new WorkshopWatchLaterStorage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.items = this.convertValues(source["items"], WorkshopWatchLaterItem);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace minidump {
	
	export class CodeViewInfo {
	    signature: string;
	    guid?: string;
	    age?: number;
	    pdbPath?: string;
	    timestamp?: string;
	
	    static createFrom(source: any = {}) {
	        return new CodeViewInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.signature = source["signature"];
	        this.guid = source["guid"];
	        this.age = source["age"];
	        this.pdbPath = source["pdbPath"];
	        this.timestamp = source["timestamp"];
	    }
	}
	export class CommentInfo {
	    stream: string;
	    text: string;
	
	    static createFrom(source: any = {}) {
	        return new CommentInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.stream = source["stream"];
	        this.text = source["text"];
	    }
	}
	export class HexPreview {
	    bytes: number;
	    truncated: boolean;
	    text: string;
	
	    static createFrom(source: any = {}) {
	        return new HexPreview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.bytes = source["bytes"];
	        this.truncated = source["truncated"];
	        this.text = source["text"];
	    }
	}
	export class ContextInfo {
	    architecture: string;
	    size: number;
	    rva: string;
	    contextFlags: string;
	    registers: Record<string, string>;
	    preview: HexPreview;
	
	    static createFrom(source: any = {}) {
	        return new ContextInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.architecture = source["architecture"];
	        this.size = source["size"];
	        this.rva = source["rva"];
	        this.contextFlags = source["contextFlags"];
	        this.registers = source["registers"];
	        this.preview = this.convertValues(source["preview"], HexPreview);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Location {
	    size: number;
	    rva: string;
	
	    static createFrom(source: any = {}) {
	        return new Location(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.size = source["size"];
	        this.rva = source["rva"];
	    }
	}
	export class ExceptionInfo {
	    threadId: number;
	    code: string;
	    codeName: string;
	    flags: string;
	    record: string;
	    address: string;
	    numberParameters: number;
	    parameters: string[];
	    contextDescriptor: Location;
	    context: ContextInfo;
	
	    static createFrom(source: any = {}) {
	        return new ExceptionInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.threadId = source["threadId"];
	        this.code = source["code"];
	        this.codeName = source["codeName"];
	        this.flags = source["flags"];
	        this.record = source["record"];
	        this.address = source["address"];
	        this.numberParameters = source["numberParameters"];
	        this.parameters = source["parameters"];
	        this.contextDescriptor = this.convertValues(source["contextDescriptor"], Location);
	        this.context = this.convertValues(source["context"], ContextInfo);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class FileInfo {
	    path: string;
	    name: string;
	    size: number;
	    lastModified: string;
	
	    static createFrom(source: any = {}) {
	        return new FileInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.name = source["name"];
	        this.size = source["size"];
	        this.lastModified = source["lastModified"];
	    }
	}
	export class HeaderInfo {
	    signature: string;
	    signatureAscii: string;
	    version: string;
	    formatVersion: number;
	    implementationVersion: number;
	    numberOfStreams: number;
	    streamDirectoryRva: string;
	    checksum: string;
	    timeDateStampUnix: number;
	    timeDateStampUtc: string;
	    flags: string;
	    flagNames: string[];
	
	    static createFrom(source: any = {}) {
	        return new HeaderInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.signature = source["signature"];
	        this.signatureAscii = source["signatureAscii"];
	        this.version = source["version"];
	        this.formatVersion = source["formatVersion"];
	        this.implementationVersion = source["implementationVersion"];
	        this.numberOfStreams = source["numberOfStreams"];
	        this.streamDirectoryRva = source["streamDirectoryRva"];
	        this.checksum = source["checksum"];
	        this.timeDateStampUnix = source["timeDateStampUnix"];
	        this.timeDateStampUtc = source["timeDateStampUtc"];
	        this.flags = source["flags"];
	        this.flagNames = source["flagNames"];
	    }
	}
	
	
	export class MemoryBlock {
	    startAddress: string;
	    endAddress: string;
	    size: number;
	    rva: string;
	    preview: HexPreview;
	
	    static createFrom(source: any = {}) {
	        return new MemoryBlock(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.startAddress = source["startAddress"];
	        this.endAddress = source["endAddress"];
	        this.size = source["size"];
	        this.rva = source["rva"];
	        this.preview = this.convertValues(source["preview"], HexPreview);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class MemoryInfoEntry {
	    index: number;
	    baseAddress: string;
	    allocationBase: string;
	    allocationProtect: string;
	    allocationProtectName: string;
	    regionSize: number;
	    state: string;
	    stateName: string;
	    protect: string;
	    protectName: string;
	    type: string;
	    typeName: string;
	
	    static createFrom(source: any = {}) {
	        return new MemoryInfoEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.index = source["index"];
	        this.baseAddress = source["baseAddress"];
	        this.allocationBase = source["allocationBase"];
	        this.allocationProtect = source["allocationProtect"];
	        this.allocationProtectName = source["allocationProtectName"];
	        this.regionSize = source["regionSize"];
	        this.state = source["state"];
	        this.stateName = source["stateName"];
	        this.protect = source["protect"];
	        this.protectName = source["protectName"];
	        this.type = source["type"];
	        this.typeName = source["typeName"];
	    }
	}
	export class MemoryRange {
	    index: number;
	    source: string;
	    startAddress: string;
	    endAddress: string;
	    size: number;
	    rva: string;
	    preview: HexPreview;
	
	    static createFrom(source: any = {}) {
	        return new MemoryRange(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.index = source["index"];
	        this.source = source["source"];
	        this.startAddress = source["startAddress"];
	        this.endAddress = source["endAddress"];
	        this.size = source["size"];
	        this.rva = source["rva"];
	        this.preview = this.convertValues(source["preview"], HexPreview);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class NamedValue {
	    name: string;
	    value: string;
	    hex?: string;
	    display?: string;
	
	    static createFrom(source: any = {}) {
	        return new NamedValue(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.value = source["value"];
	        this.hex = source["hex"];
	        this.display = source["display"];
	    }
	}
	export class MiscInfo {
	    sizeOfInfo: number;
	    flags1: string;
	    flagNames: string[];
	    processId: number;
	    processCreateTimeUnix: number;
	    processCreateTimeUtc: string;
	    processUserTimeSeconds: number;
	    processKernelTimeSeconds: number;
	    processorMaxMhz: number;
	    processorCurrentMhz: number;
	    processorMhzLimit: number;
	    processorMaxIdleState: number;
	    processorCurrentIdleState: number;
	    rawFields: NamedValue[];
	
	    static createFrom(source: any = {}) {
	        return new MiscInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sizeOfInfo = source["sizeOfInfo"];
	        this.flags1 = source["flags1"];
	        this.flagNames = source["flagNames"];
	        this.processId = source["processId"];
	        this.processCreateTimeUnix = source["processCreateTimeUnix"];
	        this.processCreateTimeUtc = source["processCreateTimeUtc"];
	        this.processUserTimeSeconds = source["processUserTimeSeconds"];
	        this.processKernelTimeSeconds = source["processKernelTimeSeconds"];
	        this.processorMaxMhz = source["processorMaxMhz"];
	        this.processorCurrentMhz = source["processorCurrentMhz"];
	        this.processorMhzLimit = source["processorMhzLimit"];
	        this.processorMaxIdleState = source["processorMaxIdleState"];
	        this.processorCurrentIdleState = source["processorCurrentIdleState"];
	        this.rawFields = this.convertValues(source["rawFields"], NamedValue);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ModuleHit {
	    index: number;
	    path: string;
	    fileName: string;
	    baseAddress: string;
	    sizeOfImage: number;
	    offset: string;
	
	    static createFrom(source: any = {}) {
	        return new ModuleHit(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.index = source["index"];
	        this.path = source["path"];
	        this.fileName = source["fileName"];
	        this.baseAddress = source["baseAddress"];
	        this.sizeOfImage = source["sizeOfImage"];
	        this.offset = source["offset"];
	    }
	}
	export class VersionInfo {
	    signature: string;
	    structVersion: string;
	    fileVersion: string;
	    productVersion: string;
	    fileFlagsMask: string;
	    fileFlags: string;
	    fileOs: string;
	    fileType: string;
	    fileTypeName: string;
	    fileSubtype: string;
	    fileDate: string;
	
	    static createFrom(source: any = {}) {
	        return new VersionInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.signature = source["signature"];
	        this.structVersion = source["structVersion"];
	        this.fileVersion = source["fileVersion"];
	        this.productVersion = source["productVersion"];
	        this.fileFlagsMask = source["fileFlagsMask"];
	        this.fileFlags = source["fileFlags"];
	        this.fileOs = source["fileOs"];
	        this.fileType = source["fileType"];
	        this.fileTypeName = source["fileTypeName"];
	        this.fileSubtype = source["fileSubtype"];
	        this.fileDate = source["fileDate"];
	    }
	}
	export class ModuleInfo {
	    index: number;
	    baseAddress: string;
	    endAddress: string;
	    sizeOfImage: number;
	    checksum: string;
	    timeDateStampUnix: number;
	    timeDateStampUtc: string;
	    path: string;
	    fileName: string;
	    version: VersionInfo;
	    codeView?: CodeViewInfo;
	    cvRecord: Location;
	    miscRecord: Location;
	
	    static createFrom(source: any = {}) {
	        return new ModuleInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.index = source["index"];
	        this.baseAddress = source["baseAddress"];
	        this.endAddress = source["endAddress"];
	        this.sizeOfImage = source["sizeOfImage"];
	        this.checksum = source["checksum"];
	        this.timeDateStampUnix = source["timeDateStampUnix"];
	        this.timeDateStampUtc = source["timeDateStampUtc"];
	        this.path = source["path"];
	        this.fileName = source["fileName"];
	        this.version = this.convertValues(source["version"], VersionInfo);
	        this.codeView = this.convertValues(source["codeView"], CodeViewInfo);
	        this.cvRecord = this.convertValues(source["cvRecord"], Location);
	        this.miscRecord = this.convertValues(source["miscRecord"], Location);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class RawFieldStream {
	    size: number;
	    fields: NamedValue[];
	    preview: HexPreview;
	
	    static createFrom(source: any = {}) {
	        return new RawFieldStream(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.size = source["size"];
	        this.fields = this.convertValues(source["fields"], NamedValue);
	        this.preview = this.convertValues(source["preview"], HexPreview);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ThreadName {
	    threadId: number;
	    name: string;
	
	    static createFrom(source: any = {}) {
	        return new ThreadName(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.threadId = source["threadId"];
	        this.name = source["name"];
	    }
	}
	export class ThreadState {
	    dumpFlags: string;
	    dumpFlagNames: string[];
	    dumpError: string;
	    exitStatus: string;
	    createTimeUtc: string;
	    exitTimeUtc: string;
	    kernelTime100ns: string;
	    userTime100ns: string;
	    startAddress: string;
	    affinity: string;
	
	    static createFrom(source: any = {}) {
	        return new ThreadState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.dumpFlags = source["dumpFlags"];
	        this.dumpFlagNames = source["dumpFlagNames"];
	        this.dumpError = source["dumpError"];
	        this.exitStatus = source["exitStatus"];
	        this.createTimeUtc = source["createTimeUtc"];
	        this.exitTimeUtc = source["exitTimeUtc"];
	        this.kernelTime100ns = source["kernelTime100ns"];
	        this.userTime100ns = source["userTime100ns"];
	        this.startAddress = source["startAddress"];
	        this.affinity = source["affinity"];
	    }
	}
	export class ThreadInfo {
	    threadId: number;
	    name: string;
	    suspendCount: number;
	    priorityClass: number;
	    priority: number;
	    teb: string;
	    stack: MemoryBlock;
	    context: ContextInfo;
	    threadState?: ThreadState;
	
	    static createFrom(source: any = {}) {
	        return new ThreadInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.threadId = source["threadId"];
	        this.name = source["name"];
	        this.suspendCount = source["suspendCount"];
	        this.priorityClass = source["priorityClass"];
	        this.priority = source["priority"];
	        this.teb = source["teb"];
	        this.stack = this.convertValues(source["stack"], MemoryBlock);
	        this.context = this.convertValues(source["context"], ContextInfo);
	        this.threadState = this.convertValues(source["threadState"], ThreadState);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SystemInfo {
	    processorArchitecture: string;
	    architectureName: string;
	    processorLevel: number;
	    processorRevision: string;
	    numberOfProcessors: number;
	    productType: number;
	    productTypeName: string;
	    majorVersion: number;
	    minorVersion: number;
	    buildNumber: number;
	    platformId: number;
	    platformName: string;
	    csdVersion: string;
	    suiteMask: string;
	    cpuVendor: string;
	    cpuVersion: string;
	    cpuFeatures: string;
	    amdExtendedFeatures: string;
	    processorFeatures: NamedValue[];
	
	    static createFrom(source: any = {}) {
	        return new SystemInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.processorArchitecture = source["processorArchitecture"];
	        this.architectureName = source["architectureName"];
	        this.processorLevel = source["processorLevel"];
	        this.processorRevision = source["processorRevision"];
	        this.numberOfProcessors = source["numberOfProcessors"];
	        this.productType = source["productType"];
	        this.productTypeName = source["productTypeName"];
	        this.majorVersion = source["majorVersion"];
	        this.minorVersion = source["minorVersion"];
	        this.buildNumber = source["buildNumber"];
	        this.platformId = source["platformId"];
	        this.platformName = source["platformName"];
	        this.csdVersion = source["csdVersion"];
	        this.suiteMask = source["suiteMask"];
	        this.cpuVendor = source["cpuVendor"];
	        this.cpuVersion = source["cpuVersion"];
	        this.cpuFeatures = source["cpuFeatures"];
	        this.amdExtendedFeatures = source["amdExtendedFeatures"];
	        this.processorFeatures = this.convertValues(source["processorFeatures"], NamedValue);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class StreamInfo {
	    index: number;
	    type: number;
	    name: string;
	    size: number;
	    rva: string;
	    end: string;
	
	    static createFrom(source: any = {}) {
	        return new StreamInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.index = source["index"];
	        this.type = source["type"];
	        this.name = source["name"];
	        this.size = source["size"];
	        this.rva = source["rva"];
	        this.end = source["end"];
	    }
	}
	export class Report {
	    file: FileInfo;
	    header: HeaderInfo;
	    streams: StreamInfo[];
	    system?: SystemInfo;
	    misc?: MiscInfo;
	    exception?: ExceptionInfo;
	    exceptionModule?: ModuleHit;
	    threads: ThreadInfo[];
	    threadNames: ThreadName[];
	    modules: ModuleInfo[];
	    memoryRanges: MemoryRange[];
	    memoryInfo: MemoryInfoEntry[];
	    systemMemory?: RawFieldStream;
	    processVmCounters?: RawFieldStream;
	    comments: CommentInfo[];
	    parseWarnings: string[];
	
	    static createFrom(source: any = {}) {
	        return new Report(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.file = this.convertValues(source["file"], FileInfo);
	        this.header = this.convertValues(source["header"], HeaderInfo);
	        this.streams = this.convertValues(source["streams"], StreamInfo);
	        this.system = this.convertValues(source["system"], SystemInfo);
	        this.misc = this.convertValues(source["misc"], MiscInfo);
	        this.exception = this.convertValues(source["exception"], ExceptionInfo);
	        this.exceptionModule = this.convertValues(source["exceptionModule"], ModuleHit);
	        this.threads = this.convertValues(source["threads"], ThreadInfo);
	        this.threadNames = this.convertValues(source["threadNames"], ThreadName);
	        this.modules = this.convertValues(source["modules"], ModuleInfo);
	        this.memoryRanges = this.convertValues(source["memoryRanges"], MemoryRange);
	        this.memoryInfo = this.convertValues(source["memoryInfo"], MemoryInfoEntry);
	        this.systemMemory = this.convertValues(source["systemMemory"], RawFieldStream);
	        this.processVmCounters = this.convertValues(source["processVmCounters"], RawFieldStream);
	        this.comments = this.convertValues(source["comments"], CommentInfo);
	        this.parseWarnings = source["parseWarnings"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	
	
	

}

export namespace network {
	
	export class IPOption {
	    ip: string;
	    category: string;
	    recommend?: string;
	
	    static createFrom(source: any = {}) {
	        return new IPOption(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ip = source["ip"];
	        this.category = source["category"];
	        this.recommend = source["recommend"];
	    }
	}
	export class WorkshopProxyConfig {
	    enabled: boolean;
	    type: string;
	    host: string;
	    port: number;
	
	    static createFrom(source: any = {}) {
	        return new WorkshopProxyConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.type = source["type"];
	        this.host = source["host"];
	        this.port = source["port"];
	    }
	}

}

export namespace parser {
	
	export class ChapterInfo {
	    title: string;
	    modes: string[];
	
	    static createFrom(source: any = {}) {
	        return new ChapterInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.title = source["title"];
	        this.modes = source["modes"];
	    }
	}
	export class VPKFile {
	    name: string;
	    path: string;
	    size: number;
	    primaryTag: string;
	    secondaryTags: string[];
	    location: string;
	    enabled: boolean;
	    campaign: string;
	    chapters: Record<string, ChapterInfo>;
	    mode: string;
	    previewImage: string;
	    lastModified: string;
	    title: string;
	    author: string;
	    version: string;
	    desc: string;
	    addonURL0: string;
	    workshopId: string;
	    hasUpdate: boolean;
	
	    static createFrom(source: any = {}) {
	        return new VPKFile(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.path = source["path"];
	        this.size = source["size"];
	        this.primaryTag = source["primaryTag"];
	        this.secondaryTags = source["secondaryTags"];
	        this.location = source["location"];
	        this.enabled = source["enabled"];
	        this.campaign = source["campaign"];
	        this.chapters = this.convertValues(source["chapters"], ChapterInfo, true);
	        this.mode = source["mode"];
	        this.previewImage = source["previewImage"];
	        this.lastModified = source["lastModified"];
	        this.title = source["title"];
	        this.author = source["author"];
	        this.version = source["version"];
	        this.desc = source["desc"];
	        this.addonURL0 = source["addonURL0"];
	        this.workshopId = source["workshopId"];
	        this.hasUpdate = source["hasUpdate"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

