require 'json'

package = JSON.parse(File.read(File.join(__dir__, '..', 'package.json')))

Pod::Spec.new do |s|
  s.name           = 'OpenhongguoReactNative'
  s.version        = package['version']
  s.summary        = package['description']
  s.license        = package['license']
  s.homepage       = 'https://github.com/beilunyang/openhongguo'
  s.author         = 'beilunyang'
  s.platforms      = { :ios => '15.1' }
  s.source         = { :git => 'https://github.com/beilunyang/openhongguo.git', :tag => "v#{s.version}" }
  s.static_framework = true
  s.swift_version  = '5.9'

  s.dependency 'ExpoModulesCore'

  # CocoaPods evaluates this spec from the repository root when linting the
  # tagged source, but from the npm package root when Expo autolinks a local
  # installation. Keep both layouts valid so the Swift module and its xcframework
  # are included in real React Native apps as well as source-release validation.
  repository_root = File.expand_path('../../..', __dir__)
  if File.file?(File.join(repository_root, 'go.mod')) &&
     File.directory?(File.join(repository_root, 'bindings', 'react-native', 'ios'))
    s.source_files = 'bindings/react-native/ios/*.swift'
    s.vendored_frameworks = 'bindings/react-native/ios/OpenhongguoCore.xcframework'
  else
    # Expo autolinking points CocoaPods at the ios/ directory that contains this podspec.
    s.source_files = '*.swift'
    s.vendored_frameworks = 'OpenhongguoCore.xcframework'
  end
end
