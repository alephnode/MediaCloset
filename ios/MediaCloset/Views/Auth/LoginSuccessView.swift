//
//  Views/Auth/LoginSuccessView.swift
//  MediaCloset
//
//  Success animation shown after login, transitions to main app
//

import SwiftUI

struct LoginSuccessView: View {
    @Environment(AuthManager.self) private var authManager
    
    @State private var showCheckmark = false
    @State private var showText = false
    @State private var checkmarkScale: CGFloat = 0.5
    @State private var circleProgress: CGFloat = 0
    
    var body: some View {
        ZStack {
            Color(.systemBackground).ignoresSafeArea()
            
            VStack(spacing: 24) {
                // Animated checkmark circle
                ZStack {
                    // Background circle
                    Circle()
                        .stroke(Color.primary.opacity(0.1), lineWidth: 4)
                        .frame(width: 100, height: 100)
                    
                    // Animated progress circle
                    Circle()
                        .trim(from: 0, to: circleProgress)
                        .stroke(Color.primary, style: StrokeStyle(lineWidth: 4, lineCap: .round))
                        .frame(width: 100, height: 100)
                        .rotationEffect(.degrees(-90))
                    
                    // Checkmark
                    Image(systemName: "checkmark")
                        .font(.system(size: 44, weight: .bold))
                        .foregroundStyle(.primary)
                        .scaleEffect(showCheckmark ? 1.0 : checkmarkScale)
                        .opacity(showCheckmark ? 1.0 : 0.0)
                }
                
                // Welcome text
                VStack(spacing: 8) {
                    Text("Welcome!")
                        .font(.system(size: 32, weight: .bold))
                        .foregroundStyle(.primary)
                    
                    if let user = authManager.currentUser {
                        Text(user.email)
                            .font(.system(size: 17))
                            .foregroundStyle(.secondary)
                    }
                }
                .opacity(showText ? 1.0 : 0.0)
                .offset(y: showText ? 0 : 20)
            }
        }
        .navigationBarBackButtonHidden(true)
        .onAppear {
            animateSuccess()
        }
    }
    
    private func animateSuccess() {
        // Animate circle progress
        withAnimation(.easeInOut(duration: 0.5)) {
            circleProgress = 1.0
        }
        
        Task {
            // Each step waits until a fixed time after the start
            let start = ContinuousClock.now

            // Show checkmark after circle completes
            try? await Task.sleep(until: start + .seconds(0.4))
            withAnimation(.spring(response: 0.4, dampingFraction: 0.6)) {
                showCheckmark = true
            }

            // Show text
            try? await Task.sleep(until: start + .seconds(0.6))
            withAnimation(.easeOut(duration: 0.3)) {
                showText = true
            }

            // Transition to main app
            try? await Task.sleep(until: start + .seconds(2.0))
            authManager.completeAuthentication()
        }
    }
}

#Preview {
    LoginSuccessView()
        .environment(AuthManager.shared)
}
