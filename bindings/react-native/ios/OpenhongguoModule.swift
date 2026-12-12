import ExpoModulesCore
import Foundation
import OpenhongguoCore

/// react-native-openhongguo 的原生层，直接调用 gomobile 编译的 Go core。
/// SDK 的每个方法都经过 call(client, method, argsJson)，结果是 core 返回的
/// JSON（{"result": …} 或 {"error": …}），由 JS 端解码。
public class OpenhongguoModule: Module {
  private let lock = NSLock()
  private var clients: [Int: CoreClient] = [:]
  private struct PendingCall {
    let clientID: Int
    var call: CoreCall?
    var cancelRequested = false
  }
  private var pendingCalls: [UUID: PendingCall] = [:]
  private var destroyed = false
  private var nextId = 0

  public func definition() -> ModuleDefinition {
    Name("Openhongguo")

    Events("log")

    OnDestroy {
      self.lock.lock()
      self.destroyed = true
      let calls = self.pendingCalls.values.compactMap(\.call)
      self.pendingCalls.removeAll()
      self.clients.removeAll()
      self.lock.unlock()
      // Cancel outside the lock because cancellation completes the Go callback.
      calls.forEach { $0.cancel() }
    }

    // Application Support 下的目录不参与备份，设备档案不会迁移到别的设备。
    Function("defaultProfilePath") { () throws -> String in
      var dir = try FileManager.default.url(
        for: .applicationSupportDirectory, in: .userDomainMask, appropriateFor: nil, create: true
      ).appendingPathComponent("openhongguo", isDirectory: true)
      try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
      var values = URLResourceValues()
      values.isExcludedFromBackup = true
      try dir.setResourceValues(values)
      return dir.appendingPathComponent("anonymous.json").path
    }

    // 返回 {"id": n} 或 {"error": {...}} 形式的 JSON，错误码不会丢。
    Function("createClient") { (profilePath: String, configJson: String, log: Bool) -> String in
      self.lock.lock()
      guard !self.destroyed else {
        self.lock.unlock()
        return "{\"error\":{\"code\":\"INVALID_OPTIONS\",\"message\":\"openhongguo: module was destroyed\"}}"
      }
      self.nextId += 1
      let id = self.nextId
      self.lock.unlock()
      let logger = log ? Logger { [weak self] line in self?.sendEvent("log", ["client": id, "line": line]) } : nil
      var err: NSError?
      guard let client = CoreNewClient(profilePath, configJson, logger, &err) else {
        let msg = err?.localizedDescription ?? "unknown error"
        if msg.hasPrefix("{") { return "{\"error\":\(msg)}" }
        let quoted = (try? JSONEncoder().encode(msg)).flatMap { String(data: $0, encoding: .utf8) } ?? "\"\""
        return "{\"error\":{\"code\":\"UNKNOWN\",\"message\":\(quoted)}}"
      }
      self.lock.lock()
      let shouldStore = !self.destroyed
      if shouldStore {
        self.clients[id] = client
      }
      self.lock.unlock()
      guard shouldStore else {
        return "{\"error\":{\"code\":\"INVALID_OPTIONS\",\"message\":\"openhongguo: module was destroyed\"}}"
      }
      return "{\"id\":\(id)}"
    }

    Function("releaseClient") { (id: Int) in
      self.lock.lock()
      self.clients[id] = nil
      let callIDs = self.pendingCalls.filter { $0.value.clientID == id }.map(\.key)
      let calls = callIDs.compactMap { callID -> CoreCall? in
        guard var pending = self.pendingCalls[callID] else { return nil }
        // Keep the token until its cancellation callback resolves the JS Promise.
        // If start() has not returned a handle yet, the handoff below cancels it.
        pending.cancelRequested = true
        self.pendingCalls[callID] = pending
        return pending.call
      }
      self.lock.unlock()
      calls.forEach { $0.cancel() }
    }

    AsyncFunction("call") { (id: Int, method: String, argsJson: String, promise: Promise) in
      let callID = UUID()
      self.lock.lock()
      let client = self.clients[id]
      let canStart = !self.destroyed && client != nil
      if canStart {
        self.pendingCalls[callID] = PendingCall(clientID: id, call: nil)
      }
      self.lock.unlock()
      guard let client, canStart else {
        promise.resolve("{\"error\":{\"code\":\"INVALID_OPTIONS\",\"message\":\"openhongguo: client was released\"}}")
        return
      }

      let call = client.start(method, argsJSON: argsJson, callback: Callback { [weak self] result in
        guard let self else { return }
        if self.finishCall(callID) {
          promise.resolve(result)
        }
      })

      // Start may complete synchronously before returning its cancellation handle.
      // Honor a releaseClient that raced while the handle was being created.
      self.lock.lock()
      if var pending = self.pendingCalls[callID] {
        pending.call = call
        let cancelImmediately = pending.cancelRequested || self.destroyed
        self.pendingCalls[callID] = pending
        self.lock.unlock()
        if cancelImmediately {
          call?.cancel()
        }
      } else {
        // OnDestroy removed the token while start() was in progress.
        self.lock.unlock()
        call?.cancel()
      }
    }

  }

  private func finishCall(_ id: UUID) -> Bool {
    self.lock.lock()
    let pending = self.pendingCalls.removeValue(forKey: id)
    let shouldResolve: Bool
    if pending != nil {
      // releaseClient removes the client, but the live JS runtime still needs
      // the cancellation result. Only engine destruction suppresses delivery.
      shouldResolve = !self.destroyed
    } else {
      shouldResolve = false
    }
    self.lock.unlock()
    return shouldResolve
  }
}

private final class Callback: NSObject, CoreCallbackProtocol {
  let handler: (String) -> Void
  init(_ handler: @escaping (String) -> Void) { self.handler = handler }
  func done(_ resultJSON: String?) { handler(resultJSON ?? "") }
}

private final class Logger: NSObject, CoreLoggerProtocol {
  let sink: (String) -> Void
  init(_ sink: @escaping (String) -> Void) { self.sink = sink }
  func log(_ line: String?) { sink(line ?? "") }
}
