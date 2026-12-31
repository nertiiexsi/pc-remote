import SwiftUI
import PhotosUI
import UniformTypeIdentifiers
import UIKit

struct ShareSheet: UIViewControllerRepresentable {
    var items: [Any]

    func makeUIViewController(context: Context) -> UIActivityViewController {
        UIActivityViewController(activityItems: items, applicationActivities: nil)
    }

    func updateUIViewController(_ uiViewController: UIActivityViewController, context: Context) {}
}

struct FilesView: View {
    @EnvironmentObject var client: RemoteClient

    @State private var roots: [FileRoot] = []
    @State private var currentPath = ""
    @State private var parentPath = ""
    @State private var items: [FileItem] = []
    @State private var search = ""
    @State private var loading = false
    @State private var showFileImporter = false
    @State private var selectedPhoto: PhotosPickerItem?
    @State private var showMkdir = false
    @State private var newFolderName = ""
    @State private var shareURL: URL?
    @State private var pendingDelete: FileItem?
    @State private var toastMsg: String?

    var filteredItems: [FileItem] {
        let q = search.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        if q.isEmpty { return items }
        return items.filter { $0.name.lowercased().contains(q) }
    }

    var body: some View {
        ZStack {
            Theme.bg.ignoresSafeArea()
            VStack(spacing: 10) {
                rootsStrip
                toolbarRow
                if loading {
                    ProgressView()
                        .tint(Theme.accent)
                        .padding()
                }
                List {
                    ForEach(filteredItems) { item in
                        Button {
                            if item.isDir {
                                Task { await openDir(item.path) }
                            } else {
                                Task { await downloadAndShare(item) }
                            }
                        } label: {
                            HStack(spacing: 12) {
                                Image(systemName: item.isDir ? "folder.fill" : fileIcon(item.name))
                                    .foregroundColor(item.isDir ? .yellow : Theme.accent)
                                    .font(.title3)
                                    .frame(width: 28)
                                VStack(alignment: .leading, spacing: 2) {
                                    Text(item.name)
                                        .font(.subheadline.weight(.medium))
                                        .foregroundColor(.white)
                                        .lineLimit(1)
                                    Text(item.isDir ? "Folder" : formatBytesSigned(item.size))
                                        .font(.caption2)
                                        .foregroundColor(.secondary)
                                }
                                Spacer()
                                if item.isDir {
                                    Image(systemName: "chevron.right")
                                        .font(.caption)
                                        .foregroundColor(.secondary)
                                }
                            }
                            .padding(.vertical, 2)
                        }
                        .listRowBackground(Theme.card)
                        .contextMenu {
                            if !item.isDir {
                                Button {
                                    Task { await downloadAndShare(item) }
                                } label: {
                                    Label("Pobierz / Udostępnij", systemImage: "square.and.arrow.down")
                                }
                            }
                            Button {
                                Task {
                                    try? await client.openFileOnPC(path: item.path)
                                    showToast("Otwarto na PC")
                                }
                            } label: {
                                Label("Otwórz na PC", systemImage: "display")
                            }
                            Button(role: .destructive) {
                                pendingDelete = item
                            } label: {
                                Label("Usuń", systemImage: "trash")
                            }
                        }
                    }
                }
                .listStyle(.plain)
                .scrollContentBackground(.hidden)
                .refreshable {
                    await openDir(currentPath)
                }
            }
            .padding(.top, 10)

            if let msg = toastMsg {
                VStack {
                    Spacer()
                    Text(msg)
                        .font(.footnote.weight(.semibold))
                        .padding(.horizontal, 16)
                        .padding(.vertical, 10)
                        .background(Color.black.opacity(0.84))
                        .foregroundColor(.white)
                        .cornerRadius(999)
                        .padding(.bottom, 16)
                }
            }
        }
        .onAppear {
            Task { await initialLoad() }
        }
        .fileImporter(isPresented: $showFileImporter, allowedContentTypes: [.item], allowsMultipleSelection: false) { result in
            switch result {
            case .success(let urls):
                if let url = urls.first {
                    Task { await uploadLocalFile(url) }
                }
            case .failure(let err):
                showToast(err.localizedDescription)
            }
        }
        .onChange(of: selectedPhoto) { item in
            guard let item = item else { return }
            Task {
                if let data = try? await item.loadTransferable(type: Data.self) {
                    let ext = item.supportedContentTypes.first?.preferredFilenameExtension ?? "jpg"
                    let fname = "media_\(Int(Date().timeIntervalSince1970)).\(ext)"
                    await uploadRawData(data, fileName: fname)
                } else {
                    showToast("Nie udało się wczytać pliku")
                }
                selectedPhoto = nil
            }
        }
        .sheet(isPresented: Binding(get: { shareURL != nil }, set: { if !$0 { shareURL = nil } })) {
            if let url = shareURL {
                ShareSheet(items: [url])
            }
        }
        .alert("Nowy folder", isPresented: $showMkdir) {
            TextField("Nazwa folderu", text: $newFolderName)
            Button("Anuluj", role: .cancel) { newFolderName = "" }
            Button("Utwórz") {
                let name = newFolderName.trimmingCharacters(in: .whitespacesAndNewlines)
                newFolderName = ""
                guard !name.isEmpty else { return }
                Task {
                    do {
                        try await client.createFolder(dir: currentPath, name: name)
                        await openDir(currentPath)
                    } catch {
                        showToast(error.localizedDescription)
                    }
                }
            }
        }
        .alert(
            "Usunąć element?",
            isPresented: Binding(get: { pendingDelete != nil }, set: { if !$0 { pendingDelete = nil } })
        ) {
            Button("Anuluj", role: .cancel) {}
            Button("Usuń", role: .destructive) {
                if let target = pendingDelete {
                    Task {
                        do {
                            try await client.deleteFile(path: target.path)
                            await openDir(currentPath)
                            showToast("Usunięto")
                        } catch {
                            showToast(error.localizedDescription)
                        }
                    }
                }
            }
        } message: {
            Text(pendingDelete?.name ?? "")
        }
    }

    private var rootsStrip: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 8) {
                ForEach(roots) { root in
                    Button {
                        Task { await openDir(root.path) }
                    } label: {
                        HStack(spacing: 5) {
                            Image(systemName: root.kind == "drive" ? "internaldrive" : "folder")
                            Text(root.name)
                        }
                        .font(.caption.weight(.semibold))
                        .padding(.horizontal, 12)
                        .padding(.vertical, 8)
                        .background(currentPath.caseInsensitiveCompare(root.path) == .orderedSame ? Theme.accent : Theme.card)
                        .foregroundColor(.white)
                        .cornerRadius(10)
                    }
                }
            }
            .padding(.horizontal, 12)
        }
    }

    private var toolbarRow: some View {
        VStack(spacing: 8) {
            HStack(spacing: 8) {
                if !parentPath.isEmpty {
                    Button {
                        Task { await openDir(parentPath) }
                    } label: {
                        Image(systemName: "arrow.up")
                            .padding(9)
                            .background(Theme.cardAlt)
                            .foregroundColor(.white)
                            .cornerRadius(10)
                    }
                }
                Text(currentPath.isEmpty ? "Wybierz folder" : currentPath)
                    .font(.caption.monospaced())
                    .lineLimit(1)
                    .truncationMode(.head)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .foregroundColor(.secondary)

                PhotosPicker(selection: $selectedPhoto, matching: .any(of: [.images, .videos])) {
                    Image(systemName: "photo.on.rectangle")
                        .padding(9)
                        .background(Theme.cardAlt)
                        .foregroundColor(.white)
                        .cornerRadius(10)
                }

                Button {
                    showFileImporter = true
                } label: {
                    Image(systemName: "arrow.up.doc.fill")
                        .padding(9)
                        .background(Theme.accent)
                        .foregroundColor(.white)
                        .cornerRadius(10)
                }

                Button {
                    showMkdir = true
                } label: {
                    Image(systemName: "folder.badge.plus")
                        .padding(9)
                        .background(Theme.cardAlt)
                        .foregroundColor(.white)
                        .cornerRadius(10)
                }
            }

            TextField("Filtruj pliki...", text: $search)
                .textInputAutocapitalization(.never)
                .autocorrectionDisabled(true)
                .padding(9)
                .background(Theme.card)
                .cornerRadius(10)
        }
        .padding(.horizontal, 12)
    }

    private func fileIcon(_ name: String) -> String {
        let ext = (name as NSString).pathExtension.lowercased()
        switch ext {
        case "png", "jpg", "jpeg", "gif", "webp", "heic", "bmp": return "photo"
        case "mp4", "mov", "mkv", "avi", "webm": return "film"
        case "mp3", "wav", "flac", "m4a", "ogg": return "music.note"
        case "zip", "rar", "7z", "tar", "gz": return "archivebox"
        case "pdf": return "doc.richtext"
        case "txt", "md", "log", "json", "csv": return "doc.text"
        case "exe", "msi": return "app.badge"
        default: return "doc"
        }
    }

    private func initialLoad() async {
        if let r = try? await client.fetchFileRoots() {
            roots = r
            if currentPath.isEmpty {
                if let dl = r.first(where: { $0.name == "Pobrane" }) ?? r.first {
                    await openDir(dl.path)
                }
            }
        }
    }

    private func openDir(_ path: String) async {
        loading = true
        defer { loading = false }
        do {
            let res = try await client.listFiles(path: path)
            currentPath = res.path
            parentPath = res.parent
            items = res.items
        } catch {
            showToast(error.localizedDescription)
        }
    }

    private func downloadAndShare(_ item: FileItem) async {
        showToast("Pobieranie \(item.name)...")
        do {
            let local = try await client.downloadFile(path: item.path, fileName: item.name)
            shareURL = local
        } catch {
            showToast(error.localizedDescription)
        }
    }

    private func uploadLocalFile(_ url: URL) async {
        let scoped = url.startAccessingSecurityScopedResource()
        defer {
            if scoped {
                url.stopAccessingSecurityScopedResource()
            }
        }
        guard let data = try? Data(contentsOf: url) else {
            showToast("Nie można odczytać pliku")
            return
        }
        await uploadRawData(data, fileName: url.lastPathComponent)
    }

    private func uploadRawData(_ data: Data, fileName: String) async {
        showToast("Wysyłanie \(fileName)...")
        do {
            let savedName = try await client.uploadFile(data: data, fileName: fileName, dir: currentPath)
            showToast("Wysłano: \(savedName)")
            await openDir(currentPath)
        } catch {
            showToast(error.localizedDescription)
        }
    }

    private func showToast(_ msg: String) {
        withAnimation { toastMsg = msg }
        DispatchQueue.main.asyncAfter(deadline: .now() + 2.4) {
            if toastMsg == msg {
                withAnimation { toastMsg = nil }
            }
        }
    }
}
