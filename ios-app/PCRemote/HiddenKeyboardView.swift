import SwiftUI
import UIKit

struct HiddenKeyboardView: UIViewRepresentable {
    @Binding var isActive: Bool
    var onText: (String) -> Void
    var onKey: (String) -> Void

    func makeCoordinator() -> Coordinator {
        Coordinator(isActive: $isActive, onText: onText, onKey: onKey)
    }

    func makeUIView(context: Context) -> UITextField {
        let tf = UITextField(frame: .zero)
        tf.autocorrectionType = .no
        tf.autocapitalizationType = .none
        tf.spellCheckingType = .no
        tf.smartQuotesType = .no
        tf.smartDashesType = .no
        tf.smartInsertDeleteType = .no
        tf.keyboardAppearance = .dark
        tf.returnKeyType = .default
        tf.text = " "
        tf.delegate = context.coordinator
        tf.alpha = 0.01
        return tf
    }

    func updateUIView(_ uiView: UITextField, context: Context) {
        if isActive && !uiView.isFirstResponder {
            DispatchQueue.main.async {
                uiView.text = " "
                uiView.becomeFirstResponder()
            }
        } else if !isActive && uiView.isFirstResponder {
            DispatchQueue.main.async {
                uiView.resignFirstResponder()
            }
        }
    }

    final class Coordinator: NSObject, UITextFieldDelegate {
        @Binding var isActive: Bool
        var onText: (String) -> Void
        var onKey: (String) -> Void

        init(isActive: Binding<Bool>, onText: @escaping (String) -> Void, onKey: @escaping (String) -> Void) {
            _isActive = isActive
            self.onText = onText
            self.onKey = onKey
        }

        func textField(_ textField: UITextField, shouldChangeCharactersIn range: NSRange, replacementString string: String) -> Bool {
            if string == "\n" {
                onKey("enter")
                textField.text = " "
                return false
            }
            if string.isEmpty && range.length > 0 {
                for _ in 0..<range.length {
                    onKey("backspace")
                }
                textField.text = " "
                return false
            }
            if !string.isEmpty {
                onText(string)
                textField.text = " "
                return false
            }
            return false
        }

        func textFieldDidEndEditing(_ textField: UITextField) {
            DispatchQueue.main.async {
                self.isActive = false
            }
        }
    }
}
